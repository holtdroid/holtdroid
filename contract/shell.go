package contract

import "fmt"

// ShellPolicy says which shell commands users may run through the agent's
// ADB proxy; providers pass it to the agent.
type ShellPolicy string

const (
	ShellFull      ShellPolicy = "full"
	ShellAllowlist ShellPolicy = "allowlist"
	ShellOff       ShellPolicy = "off"
)

func (p ShellPolicy) Validate() error {
	switch p {
	case ShellFull, ShellAllowlist, ShellOff:
		return nil
	}
	return fmt.Errorf("adb.shell must be full, allowlist or off, not %q", p)
}
