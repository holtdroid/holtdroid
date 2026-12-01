package agent

import (
	"context"
	"fmt"
	"hash/fnv"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/holtdroid/holtdroid/internal/contract"
)

var logcatLineRe = regexp.MustCompile(`^\d{2}-\d{2}\s+\d{2}:\d{2}:\d{2}\.\d{3}\s+(\d+)\s+(\d+)\s+([VDIWEFA])\s+(.*?)\s*:\s*(.*)$`)

var logLevelRank = map[string]int{"V": 0, "D": 1, "I": 2, "W": 3, "E": 4, "F": 5, "A": 5}

func (a *Agent) Logcat(ctx context.Context, q contract.LogcatQuery) (contract.LogcatResult, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	bufFlag := ""
	if q.Crashes {
		bufFlag = " -b crash"
	}
	raw, err := a.dev.Shell(ctx, fmt.Sprintf("logcat%s -v threadtime -d -t %d", bufFlag, max(limit*6, 300)))
	if err != nil {
		return contract.LogcatResult{}, err
	}
	var pids map[string]bool
	if q.PackageOnly && a.cfg.Package != "" {
		if out, err := a.dev.Shell(ctx, "pidof "+shellQuote(a.cfg.Package)+"; true"); err == nil {
			pids = map[string]bool{}
			for field := range strings.FieldsSeq(out) {
				pids[field] = true
			}
		}
	}
	return FilterLogcatLines(strings.Split(raw, "\n"), q, pids, limit), nil
}

// FilterLogcatLines applies level, PID, grep, cursor and repeat collapsing.
func FilterLogcatLines(raw []string, q contract.LogcatQuery, pids map[string]bool, limit int) contract.LogcatResult {
	minRank := logLevelRank["W"]
	if q.Crashes && q.Level == "" {
		minRank = logLevelRank["V"]
	}
	if r, ok := logLevelRank[strings.ToUpper(q.Level)]; ok {
		minRank = r
	}
	grep := strings.ToLower(strings.TrimSpace(q.Grep))

	type parsedLine struct {
		raw  string
		sig  string
		hash string
	}
	var matched []parsedLine
	for _, line := range raw {
		line = strings.TrimRight(line, "\r")
		if line == "" || strings.HasPrefix(line, "--------- beginning of ") {
			continue
		}
		sig := line
		if m := logcatLineRe.FindStringSubmatch(line); m != nil {
			if logLevelRank[m[3]] < minRank {
				continue
			}
			if len(pids) > 0 && !pids[m[1]] {
				continue
			}
			sig = m[3] + "/" + m[4] + ": " + m[5]
		} else if minRank > logLevelRank["W"] && !q.Crashes {
			continue
		}
		if grep != "" && !strings.Contains(strings.ToLower(line), grep) {
			continue
		}
		matched = append(matched, parsedLine{raw: line, sig: sig, hash: shortLineHash(line)})
	}

	if q.Cursor != "" {
		if idx := slices.IndexFunc(matched, func(p parsedLine) bool { return p.hash == q.Cursor }); idx >= 0 {
			matched = matched[idx+1:]
		}
	}

	var (
		lines     []string
		lastSig   string
		lastCount int
		collapsed int
	)
	flushCount := func() {
		if lastCount > 1 && len(lines) > 0 {
			lines[len(lines)-1] = fmt.Sprintf("%s (x%d)", lines[len(lines)-1], lastCount)
			collapsed += lastCount - 1
		}
	}
	for _, p := range matched {
		if p.sig == lastSig && len(lines) > 0 {
			lastCount++
			continue
		}
		flushCount()
		lines = append(lines, p.raw)
		lastSig = p.sig
		lastCount = 1
	}
	flushCount()

	var cursor string
	if len(matched) > 0 {
		cursor = matched[len(matched)-1].hash
	}
	if len(lines) > limit {
		lines = lines[len(lines)-limit:]
	}
	if lines == nil {
		lines = []string{}
	}
	return contract.LogcatResult{Lines: lines, Cursor: cursor, Collapsed: collapsed}
}

func shortLineHash(line string) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(line))
	return strconv.FormatUint(h.Sum64(), 36)
}
