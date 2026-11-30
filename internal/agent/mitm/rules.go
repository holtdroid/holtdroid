package mitm

import (
	"bufio"
	"bytes"
	"cmp"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lqqyt2423/go-mitmproxy/proxy"

	"github.com/holtdroid/holtdroid/internal/contract"
)

const maxRewrite = 8 << 20

type rule struct {
	contract.MITMRule
	host  *regexp.Regexp
	path  *regexp.Regexp
	find  *regexp.Regexp
	to    *url.URL
	label string
}

// glob turns host and path patterns into anchored expressions where *
// matches anything.
func glob(pattern string, fold bool) *regexp.Regexp {
	if pattern == "" {
		return nil
	}
	parts := strings.Split(pattern, "*")
	for i, p := range parts {
		parts[i] = regexp.QuoteMeta(p)
	}
	expr := "^" + strings.Join(parts, ".*") + "$"
	if fold {
		expr = "(?i)" + expr
	}
	return regexp.MustCompile(expr)
}

func compile(in contract.MITMRule) (rule, error) {
	r := rule{MITMRule: in, label: cmp.Or(in.Name, string(in.Action))}
	if h := strings.TrimSpace(in.Match.Host); h != "" {
		if strings.HasPrefix(h, "*.") {
			r.host = regexp.MustCompile(`(?i)^(.*\.)?` + regexp.QuoteMeta(h[2:]) + `$`)
		} else {
			r.host = glob(h, true)
		}
	}
	r.path = glob(in.Match.Path, false)
	for i, m := range in.Match.Methods {
		r.Match.Methods[i] = strings.ToUpper(strings.TrimSpace(m))
	}
	bad := func(format string, args ...any) (rule, error) {
		return rule{}, fmt.Errorf("%w: rule %q: %s", contract.ErrInvalid, r.label, fmt.Sprintf(format, args...))
	}
	switch in.Action {
	case contract.MITMBlock, contract.MITMMock:
	case contract.MITMRedirect:
		u, err := url.Parse(strings.TrimSpace(in.To))
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return bad("redirect needs an absolute http(s) URL in to")
		}
		r.to = u
	case contract.MITMHeaders:
		if in.Side == contract.SideSSE {
			return bad("headers apply to the request or the response")
		}
	case contract.MITMReplace:
		if in.Find == "" {
			return bad("replace needs the text to find")
		}
		expr := in.Find
		if !in.Regex {
			expr = regexp.QuoteMeta(expr)
		}
		re, err := regexp.Compile(expr)
		if err != nil {
			return bad("find: %v", err)
		}
		r.find = re
	case contract.MITMDelay:
		if in.Side == contract.SideSSE {
			return bad("delay applies to the request or the response")
		}
	default:
		return bad("unknown action %q", in.Action)
	}
	if r.Side == "" {
		r.Side = contract.SideRequest
		if in.Action == contract.MITMReplace || in.Action == contract.MITMHeaders {
			r.Side = contract.SideResponse
		}
	}
	return r, nil
}

// Compile checks rules and gives each an id; the proxy uses the result.
func Compile(in []contract.MITMRule) ([]contract.MITMRule, []rule, error) {
	out := make([]contract.MITMRule, 0, len(in))
	compiled := make([]rule, 0, len(in))
	for i, r := range in {
		if r.ID == "" {
			r.ID = "r" + strconv.Itoa(i+1) + "-" + strconv.FormatInt(time.Now().UnixNano()%1e6, 36)
		}
		if r.Match.Methods != nil {
			r.Match.Methods = slices.Clone(r.Match.Methods)
		}
		c, err := compile(r)
		if err != nil {
			return nil, nil, err
		}
		out = append(out, c.MITMRule)
		compiled = append(compiled, c)
	}
	return out, compiled, nil
}

func (r rule) matches(host, pathQuery, method string) bool {
	if !r.Enabled {
		return false
	}
	if r.host != nil && !r.host.MatchString(host) {
		return false
	}
	if r.path != nil && !r.path.MatchString(pathQuery) {
		return false
	}
	return len(r.Match.Methods) == 0 || slices.Contains(r.Match.Methods, method)
}

// target is what rules match: the host the app asked for (the Host
// header, or the name the device resolved to the address) and the path
// with its query.
func (p *Proxy) target(f *proxy.Flow) (host, pathQuery string) {
	u := f.Request.URL
	host = u.Host
	if raw := f.Request.Raw(); raw != nil && raw.Host != "" {
		host = raw.Host
	}
	host = p.name(host)
	pathQuery = u.EscapedPath()
	if pathQuery == "" {
		pathQuery = "/"
	}
	if u.RawQuery != "" {
		pathQuery += "?" + u.RawQuery
	}
	return host, pathQuery
}

func (p *Proxy) rules() []rule {
	if r := p.compiled.Load(); r != nil {
		return *r
	}
	return nil
}

// SetRules replaces the rules new requests follow.
func (p *Proxy) SetRules(in []contract.MITMRule) ([]contract.MITMRule, error) {
	out, compiled, err := Compile(in)
	if err != nil {
		return nil, err
	}
	p.compiled.Store(&compiled)
	p.ruleList.Store(&out)
	return out, nil
}

// Rules are the rules in force.
func (p *Proxy) Rules() []contract.MITMRule {
	if r := p.ruleList.Load(); r != nil {
		return slices.Clone(*r)
	}
	return []contract.MITMRule{}
}

func (p *Proxy) matching(f *proxy.Flow, side contract.MITMSide, actions ...contract.MITMAction) []rule {
	host, pq := p.target(f)
	var out []rule
	for _, r := range p.rules() {
		if slices.Contains(actions, r.Action) && (side == "" || r.Side == side) && r.matches(host, pq, f.Request.Method) {
			out = append(out, r)
		}
	}
	return out
}

// tunnelBlocked says a block rule names the host and nothing narrower: the
// proxy then intercepts its HTTPS even without decryption, so a device
// without the session's CA fails the handshake instead of reaching it.
func (p *Proxy) tunnelBlocked(name string) (rule, bool) {
	for _, r := range p.rules() {
		if r.Action == contract.MITMBlock && r.Enabled && r.host != nil && r.path == nil && len(r.Match.Methods) == 0 && r.host.MatchString(name) {
			return r, true
		}
	}
	return rule{}, false
}

func cannedResponse(r rule) *proxy.Response {
	status, ctype := r.Status, cmp.Or(r.ContentType, "text/plain; charset=utf-8")
	if status == 0 {
		status = http.StatusOK
		if r.Action == contract.MITMBlock {
			status = http.StatusForbidden
		}
	}
	h := http.Header{}
	h.Set("Content-Type", ctype)
	h.Set("Content-Length", strconv.Itoa(len(r.Body)))
	h.Set("X-Holtdroid-Rule", r.label)
	return &proxy.Response{StatusCode: status, Header: h, Body: []byte(r.Body)}
}

// beforeRequest applies the rules that act before the request goes out and
// returns their names.
func (p *Proxy) beforeRequest(f *proxy.Flow) []string {
	var used []string
	for _, r := range p.matching(f, contract.SideRequest, contract.MITMDelay) {
		time.Sleep(time.Duration(r.DelayMs) * time.Millisecond)
		used = append(used, r.label)
	}
	for _, r := range p.matching(f, "", contract.MITMBlock, contract.MITMMock) {
		f.Response = cannedResponse(r)
		return append(used, r.label)
	}
	if redirects := p.matching(f, "", contract.MITMRedirect); len(redirects) > 0 {
		r := redirects[0]
		u := *f.Request.URL
		u.Scheme, u.Host = r.to.Scheme, r.to.Host
		if r.to.Path != "" && r.to.Path != "/" {
			u.Path, u.RawPath = r.to.Path, ""
			if r.to.RawQuery != "" {
				u.RawQuery = r.to.RawQuery
			}
		}
		f.Request.URL = &u
		f.Request.Header.Set("Host", u.Host)
		used = append(used, r.label)
	}
	for _, r := range p.matching(f, contract.SideRequest, contract.MITMHeaders) {
		editHeaders(f.Request.Header, r)
		used = append(used, r.label)
	}
	return used
}

func editHeaders(h http.Header, r rule) {
	for _, k := range r.Remove {
		h.Del(k)
	}
	for k, v := range r.Set {
		h.Set(k, v)
	}
}

// requestBody rewrites a buffered request body.
func (p *Proxy) requestBody(f *proxy.Flow) []string {
	rules := p.matching(f, contract.SideRequest, contract.MITMReplace)
	if len(rules) == 0 || len(f.Request.Body) == 0 || len(f.Request.Body) > maxRewrite || f.Request.Header.Get("Content-Encoding") != "" {
		return nil
	}
	var used []string
	body := f.Request.Body
	for _, r := range rules {
		next := r.find.ReplaceAll(body, []byte(r.Replace))
		if !bytes.Equal(next, body) {
			used = append(used, r.label)
		}
		body = next
	}
	f.Request.Body = body
	f.Request.Header.Set("Content-Length", strconv.Itoa(len(body)))
	return used
}

func (p *Proxy) responseHeaders(f *proxy.Flow) []string {
	var used []string
	for _, r := range p.matching(f, contract.SideResponse, contract.MITMHeaders) {
		editHeaders(f.Response.Header, r)
		used = append(used, r.label)
	}
	for _, r := range p.matching(f, contract.SideResponse, contract.MITMDelay) {
		time.Sleep(time.Duration(r.DelayMs) * time.Millisecond)
		used = append(used, r.label)
	}
	return used
}

// responseBody rewrites a buffered response body, decoded first.
func (p *Proxy) responseBody(f *proxy.Flow) []string {
	rules := p.matching(f, contract.SideResponse, contract.MITMReplace)
	if len(rules) == 0 || f.Response == nil || len(f.Response.Body) == 0 || len(f.Response.Body) > maxRewrite {
		return nil
	}
	f.Response.ReplaceToDecodedBody()
	var used []string
	body := f.Response.Body
	for _, r := range rules {
		next := r.find.ReplaceAll(body, []byte(r.Replace))
		if !bytes.Equal(next, body) {
			used = append(used, r.label)
		}
		body = next
	}
	f.Response.Body = body
	f.Response.Header.Set("Content-Length", strconv.Itoa(len(body)))
	return used
}

// sseRewriter applies replace rules to each event of a text/event-stream
// response: an event is passed on as soon as its blank line arrives.
type sseRewriter struct {
	in    *bufio.Reader
	rules []rule
	out   bytes.Buffer
	event bytes.Buffer
	used  func(string)
	err   error
}

func newSSERewriter(in io.Reader, rules []rule, used func(string)) io.Reader {
	return &sseRewriter{in: bufio.NewReader(in), rules: rules, used: used}
}

func (s *sseRewriter) Read(b []byte) (int, error) {
	for s.out.Len() == 0 && s.err == nil {
		line, err := s.in.ReadBytes('\n')
		s.event.Write(line)
		if err != nil {
			s.flush()
			s.err = err
			break
		}
		if len(bytes.TrimRight(line, "\r\n")) == 0 {
			s.flush()
		}
	}
	if s.out.Len() > 0 {
		return s.out.Read(b)
	}
	return 0, s.err
}

func (s *sseRewriter) flush() {
	ev := s.event.Bytes()
	for _, r := range s.rules {
		next := r.find.ReplaceAll(ev, []byte(r.Replace))
		if !bytes.Equal(next, ev) && s.used != nil {
			s.used(r.label)
		}
		ev = next
	}
	s.out.Write(ev)
	s.event.Reset()
}
