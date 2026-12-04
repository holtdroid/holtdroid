package session

import (
	"cmp"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"k8s.io/apimachinery/pkg/api/resource"

	"github.com/holtdroid/holtdroid/contract"
)

const (
	// DefaultImage is the Android image when redroid.images is empty; config
	// maps merge with defaults, so the default can't be a map entry.
	DefaultImage      = "ghcr.io/holtdroid/holtdroid-redroid:15"
	DefaultAgentImage = "ghcr.io/holtdroid/holtdroid-session:main"
	DefaultAgentPort  = 18580
	DefaultTunnelPort = 18581

	ContainerAndroid = "android"
	ContainerAgent   = "agent"
	ContainerVPN     = "vpn"
	VPNConfigKey     = "config.json"
	HostCgroup       = "/host/cgroup"
	DMAHeap          = "/dev/dma_heap/system"
)

//go:embed devices.json
var devicesJSON []byte

// Redroid describes the Android container shared by the Kubernetes and Docker
// providers: one image per Android version, the screens a session may pick,
// the GPU render node (empty for software rendering), the ADB shell policy
// and whether the container runs privileged.
type Redroid struct {
	Images       map[string]string
	Screens      []contract.Display
	RefreshRates []int
	GPU          string
	DataSize     string
	Args         []string
	Dexopt       string
	Shell        contract.ShellPolicy
	Privileged   bool
}

func DefaultRedroid() Redroid {
	return Redroid{
		Screens:      DefaultScreens(),
		RefreshRates: []int{30, 60},
		GPU:          "/dev/dri/renderD128",
		DataSize:     "8Gi",
		Dexopt:       "skip",
		Shell:        contract.ShellAllowlist,
	}
}

func (r Redroid) Validate() error {
	var errs []error
	for v, image := range r.Images {
		if v == "" || image == "" {
			errs = append(errs, fmt.Errorf("redroid.images: version %q and image %q must not be empty", v, image))
		}
	}
	if err := ValidateScreens(r.Screens); err != nil {
		errs = append(errs, err)
	}
	if err := r.Shell.Validate(); err != nil {
		errs = append(errs, fmt.Errorf("redroid.shell: %w", err))
	}
	if err := validRefreshRates(r.RefreshRates); err != nil {
		errs = append(errs, err)
	}
	if !ValidDexopt(r.Dexopt) {
		errs = append(errs, fmt.Errorf("redroid.dexopt %q is not a compiler filter", r.Dexopt))
	}
	if r.DataSize != "" {
		if _, err := resource.ParseQuantity(r.DataSize); err != nil {
			errs = append(errs, fmt.Errorf("redroid.dataSize: %w", err))
		}
	}
	return errors.Join(errs...)
}

func (r Redroid) Normalize() Redroid {
	if len(r.Images) == 0 {
		r.Images = map[string]string{"15": DefaultImage}
	}
	r.Screens = CompleteScreens(r.Screens)
	return r
}

// DataLimit returns redroid.dataSize in bytes, or 0 when unset.
func (r Redroid) DataLimit() int64 {
	if r.DataSize == "" {
		return 0
	}
	q, err := resource.ParseQuantity(r.DataSize)
	if err != nil {
		return 0
	}
	return q.Value()
}

// BootArgs are redroid's kernel-style boot arguments: the GPU (or software
// guest rendering when gpu is empty), the screen and memfd instead of ashmem.
func (r Redroid) BootArgs(screen contract.Display, refreshRate int) []string {
	args := []string{
		"qemu=1",
		"androidboot.hardware=redroid",
		"androidboot.use_memfd=true",
	}
	if r.GPU != "" {
		args = append(args,
			"androidboot.redroid_gpu_mode=host",
			"androidboot.redroid_gpu_node="+r.GPU,
		)
	} else {
		args = append(args, "androidboot.redroid_gpu_mode=guest")
	}
	args = append(args,
		"androidboot.redroid_width="+strconv.Itoa(screen.Width),
		"androidboot.redroid_height="+strconv.Itoa(screen.Height),
		"androidboot.redroid_dpi="+strconv.Itoa(screen.DPI),
		"androidboot.redroid_fps="+strconv.Itoa(refreshRate),
	)
	return append(args, r.Args...)
}

// DefaultScreens are the generic screens of popular budget and mid-range
// phones, by resolution and density class, followed by a catalog of real
// devices; the first screen is the default.
func DefaultScreens() []contract.Display {
	hole := &contract.CutoutShape{Kind: "circle", Top: 11, Width: 24}
	drop := &contract.CutoutShape{Kind: "drop", Width: 48, Height: 24}
	screens := []contract.Display{
		{ID: "classic", Label: "Classic 16:9", Like: "Galaxy S5, Nexus 5X, Moto G4", Width: 1080, Height: 1920, DPI: 480, Radius: 12},
		{ID: "hd", Label: "HD+", Like: "Galaxy A05, Redmi 13C", Width: 720, Height: 1600, DPI: 280, Radius: 14, Shape: drop},
		{ID: "fhd-samsung", Label: "FHD+ 19.5:9", Like: "Galaxy A15, A25, A35", Width: 1080, Height: 2340, DPI: 420, Radius: 16, Shape: drop},
		{ID: "fhd", Label: "FHD+ 20:9", Like: "Pixel 6a–8a, Moto G54, Realme C67", Width: 1080, Height: 2400, DPI: 420, Radius: 28, Shape: hole},
		{ID: "fhd-tall", Label: "FHD+ tall", Like: "Infinix Hot 40", Width: 1080, Height: 2460, DPI: 420, Radius: 20, Shape: hole},
		{ID: "1.5k", Label: "1.5K", Like: "Redmi Note 13 Pro, Poco X6", Width: 1220, Height: 2712, DPI: 480, Radius: 32, Shape: hole},
		{ID: "compact", Label: "Compact 18:9", Like: "Redmi 6A, Galaxy J4+", Width: 720, Height: 1440, DPI: 320, Radius: 12},
		{ID: "flat", Label: "FHD+ flat", Like: "Under-display camera and slider phones", Width: 1080, Height: 2400, DPI: 420, Radius: 24},
		{ID: "tablet", Label: "Tablet", Like: "Galaxy Tab A9+", Width: 1200, Height: 1920, DPI: 240, Radius: 12},
	}
	var catalog []contract.Display
	if err := json.Unmarshal(devicesJSON, &catalog); err != nil {
		panic("session: devices.json: " + err.Error())
	}
	return append(screens, catalog...)
}

func overlayFor(s *contract.CutoutShape) string {
	switch {
	case s == nil:
		return "none"
	case (s.Kind == "circle" || s.Kind == "pill") && s.Align == "left":
		return "corner"
	case s.Kind == "circle" || s.Kind == "pill":
		return "hole"
	default:
		return "tall"
	}
}

func shapeFor(cutout string) *contract.CutoutShape {
	switch cutout {
	case "tall", "double":
		return &contract.CutoutShape{Kind: "notch", Width: 128, Height: 32}
	case "hole":
		return &contract.CutoutShape{Kind: "circle", Top: 8.5, Width: 21}
	case "corner":
		return &contract.CutoutShape{Kind: "circle", Align: "left", Offset: 24, Top: 13.5, Width: 21}
	}
	return nil
}

// CompleteScreens fills each screen's Cutout and Shape from each other.
func CompleteScreens(screens []contract.Display) []contract.Display {
	out := slices.Clone(screens)
	for i, s := range out {
		switch {
		case s.Shape == nil:
			out[i].Shape = shapeFor(s.Cutout)
		case s.Cutout == "":
			out[i].Cutout = overlayFor(s.Shape)
		}
		if out[i].Cutout == "" {
			out[i].Cutout = "none"
		}
	}
	return out
}

func ValidateScreens(screens []contract.Display) error {
	if len(screens) == 0 {
		return errors.New("redroid.screens: at least one screen is required")
	}
	seen := map[string]bool{}
	for _, s := range screens {
		switch {
		case s.ID == "" || seen[s.ID]:
			return fmt.Errorf("redroid.screens: ids must be unique and not empty (%q)", s.ID)
		case s.Width <= 0 || s.Height <= 0 || s.DPI <= 0:
			return fmt.Errorf("redroid.screens[%s]: width, height and dpi must be positive", s.ID)
		case s.Radius < 0:
			return fmt.Errorf("redroid.screens[%s]: radius must not be negative", s.ID)
		case s.Cutout != "" && !slices.Contains(contract.Cutouts, s.Cutout):
			return fmt.Errorf("redroid.screens[%s]: cutout must be one of %s", s.ID, strings.Join(contract.Cutouts, ", "))
		case s.Shape != nil && (!slices.Contains([]string{"circle", "pill", "drop", "notch"}, s.Shape.Kind) || s.Shape.Width <= 0 || s.Shape.Height < 0 || s.Shape.Top < 0):
			return fmt.Errorf("redroid.screens[%s]: shape needs a kind (circle, pill, drop, notch), a positive width and no negative size or top", s.ID)
		case s.Shape != nil && s.Shape.Align != "" && !slices.Contains([]string{"left", "center", "right"}, s.Shape.Align):
			return fmt.Errorf("redroid.screens[%s]: shape align must be left, center or right", s.ID)
		}
		seen[s.ID] = true
	}
	return nil
}

func (r Redroid) Screen(id string) (contract.Display, error) {
	if id == "" {
		return r.Screens[0], nil
	}
	i := slices.IndexFunc(r.Screens, func(s contract.Display) bool { return s.ID == id })
	if i < 0 {
		return contract.Display{}, fmt.Errorf("%w: unknown screen %q", contract.ErrInvalid, id)
	}
	return r.Screens[i], nil
}

// RefreshRate picks one of redroid.refreshRates; 0 takes the first.
func (r Redroid) RefreshRate(hz int) (int, error) {
	if hz == 0 {
		return r.RefreshRates[0], nil
	}
	if !slices.Contains(r.RefreshRates, hz) {
		return 0, fmt.Errorf("%w: refresh rate %d Hz isn't offered, pick one of %v", contract.ErrInvalid, hz, r.RefreshRates)
	}
	return hz, nil
}

func validRefreshRates(rates []int) error {
	if len(rates) == 0 {
		return errors.New("redroid.refreshRates must list at least one rate")
	}
	for i, hz := range rates {
		if hz < 1 || hz > 240 {
			return fmt.Errorf("redroid.refreshRates: %d Hz is outside 1-240", hz)
		}
		if slices.Contains(rates[:i], hz) {
			return fmt.Errorf("redroid.refreshRates: %d Hz is listed twice", hz)
		}
	}
	return nil
}

// Versions lists the configured Android versions, newest first.
func (r Redroid) Versions() []string {
	out := slices.Collect(func(yield func(string) bool) {
		for v := range r.Images {
			if !yield(v) {
				return
			}
		}
	})
	slices.SortFunc(out, func(a, b string) int { return cmp.Or(compareVersions(b, a), strings.Compare(b, a)) })
	return out
}

func (r Redroid) Image(version string) (string, string, error) {
	if version == "" {
		version = r.Versions()[0]
	}
	image, ok := r.Images[version]
	if !ok {
		return "", "", fmt.Errorf("%w: unknown Android version %q", contract.ErrInvalid, version)
	}
	return version, image, nil
}

func compareVersions(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := range max(len(as), len(bs)) {
		var x, y int
		if i < len(as) {
			x, _ = strconv.Atoi(as[i])
		}
		if i < len(bs) {
			y, _ = strconv.Atoi(bs[i])
		}
		if c := cmp.Compare(x, y); c != 0 {
			return c
		}
	}
	return 0
}

// Model names a screen for the session's capabilities.
func Model(d contract.Display) string {
	m := strings.TrimSpace(d.Brand + " " + d.Label)
	m = fmt.Sprintf("%s %d×%d", m, d.Width, d.Height)
	if d.Like != "" {
		m += " · " + d.Like
	}
	return m
}

var dexoptFilter = regexp.MustCompile(`^[a-z][a-z-]*$`)

// ValidDexopt reports whether filter can be redroid.dexopt: empty or an ART
// compiler filter name such as skip, verify or speed-profile.
func ValidDexopt(filter string) bool {
	return filter == "" || dexoptFilter.MatchString(filter)
}
