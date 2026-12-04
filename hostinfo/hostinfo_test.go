package hostinfo

import (
	"fmt"
	"testing"
	"testing/fstest"

	"github.com/holtdroid/holtdroid/contract"
)

func TestZones(t *testing.T) {
	got := Zones(fstest.MapFS{
		"sys/class/thermal/thermal_zone0/type":   {Data: []byte("x86_pkg_temp\n")},
		"sys/class/thermal/thermal_zone0/temp":   {Data: []byte("61540\n")},
		"sys/class/thermal/thermal_zone1/type":   {Data: []byte("acpitz\n")},
		"sys/class/thermal/thermal_zone1/temp":   {Data: []byte("-1\n")},
		"sys/class/thermal/cooling_device0/type": {Data: []byte("Processor\n")},
	})
	want := []contract.Temperature{{Source: contract.TemperatureHost, Type: "x86_pkg_temp", Name: "thermal_zone0", Celsius: 61.5}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got %+v", got)
	}
}

func TestRead(t *testing.T) {
	got := Read(fstest.MapFS{
		"proc/sys/kernel/hostname":            {Data: []byte("k3s-1\n")},
		"proc/sys/kernel/osrelease":           {Data: []byte("6.12.40\n")},
		"proc/cpuinfo":                        {Data: []byte("processor\t: 0\nmodel name\t: Intel(R) Core(TM) i5-8500T\n\nprocessor\t: 1\nmodel name\t: Intel(R) Core(TM) i5-8500T\n")},
		"proc/meminfo":                        {Data: []byte("MemTotal:       32768000 kB\nMemFree:  1000 kB\nMemAvailable:   16384000 kB\n")},
		"proc/loadavg":                        {Data: []byte("1.50 0.75 0.25 2/900 1234\n")},
		"proc/uptime":                         {Data: []byte("3600.50 7000.00\n")},
		"sys/class/hwmon/hwmon1/name":         {Data: []byte("coretemp\n")},
		"sys/class/hwmon/hwmon1/temp1_input":  {Data: []byte("48000\n")},
		"sys/class/hwmon/hwmon1/temp1_label":  {Data: []byte("Package id 0\n")},
		"sys/class/hwmon/hwmon1/temp10_input": {Data: []byte("45000\n")},
		"sys/class/hwmon/hwmon1/temp2_input":  {Data: []byte("46000\n")},
		"sys/class/hwmon/hwmon1/temp2_label":  {Data: []byte("Core 0\n")},
		"sys/class/hwmon/hwmon2/name":         {Data: []byte("nvme\n")},
		"sys/class/hwmon/hwmon2/temp1_input":  {Data: []byte("38850\n")},
	})
	if got.Hostname != "k3s-1" || got.Kernel != "6.12.40" || got.CPU != "Intel(R) Core(TM) i5-8500T" || got.Cores != 2 {
		t.Errorf("machine %+v", got)
	}
	if got.MemoryTotal != 32768000<<10 || got.MemoryAvailable != 16384000<<10 || got.Load1 != 1.5 || got.Load15 != 0.25 || got.Uptime != 3600.5 {
		t.Errorf("load %+v", got)
	}
	want := []contract.Temperature{
		{Source: contract.TemperatureHost, Type: "coretemp", Name: "Package id 0", Celsius: 48},
		{Source: contract.TemperatureHost, Type: "coretemp", Name: "Core 0", Celsius: 46},
		{Source: contract.TemperatureHost, Type: "coretemp", Name: "temp10", Celsius: 45},
		{Source: contract.TemperatureHost, Type: "nvme", Name: "temp1", Celsius: 38.9},
	}
	if fmt.Sprint(got.Thermal) != fmt.Sprint(want) {
		t.Errorf("thermal %+v", got.Thermal)
	}
}

func TestReadSwap(t *testing.T) {
	const swapsHeader = "Filename\t\t\t\tType\t\tSize\t\tUsed\t\tPriority\n"
	tests := []struct {
		name                  string
		meminfo, swaps        string
		total, free, zramSize int64
	}{
		{"no swap", "MemTotal: 1000 kB\nSwapTotal:       0 kB\nSwapFree:        0 kB\n", swapsHeader, 0, 0, 0},
		{"no swaps file", "MemTotal: 1000 kB\n", "", 0, 0, 0},
		{
			"disk swap", "SwapTotal:  8388604 kB\nSwapFree:   8000000 kB\n",
			swapsHeader + "/swapfile                               file\t\t8388604\t\t388604\t\t-2\n",
			8388604 << 10, 8000000 << 10, 0,
		},
		{
			"zram swap", "SwapTotal:  12582908 kB\nSwapFree:   12000000 kB\n",
			swapsHeader + "/dev/zram0                              partition\t4194300\t\t500000\t\t100\n" +
				"/dev/zram1                              partition\t4194304\t\t82908\t\t100\n" +
				"/dev/nvme0n1p3                          partition\t4194304\t\t0\t\t-2\n",
			12582908 << 10, 12000000 << 10, 8388604 << 10,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := fstest.MapFS{"proc/meminfo": {Data: []byte(tt.meminfo)}}
			if tt.swaps != "" {
				root["proc/swaps"] = &fstest.MapFile{Data: []byte(tt.swaps)}
			}
			got := Read(root)
			if got.SwapTotal != tt.total || got.SwapFree != tt.free || got.Zram != tt.zramSize {
				t.Errorf("swap %d free %d zram %d", got.SwapTotal, got.SwapFree, got.Zram)
			}
		})
	}
}
