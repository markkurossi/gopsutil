// SPDX-License-Identifier: BSD-3-Clause
//go:build freebsd

package sensors

import (
	"context"
	"fmt"

	"golang.org/x/sys/unix"

	"github.com/shirou/gopsutil/v4/internal/common"
)

// kelvinToCelsius converts a FreeBSD temperature sysctl value
// into Celsius.
//
// FreeBSD supports:
//
//	IK:  deciKelvin
//	IK3: milliKelvin
//
// A negative value indicates an invalid or unavailable sensor.
func kelvinToCelsius(raw uint32) (float64, bool) {
	v := int32(raw)
	if v < 0 {
		return 0, false
	}

	var celsius float64

	switch {
	case v >= 10000:
		// IK3: milliKelvin.
		celsius = float64(v)/1000.0 - 273.15

	default:
		// IK: deciKelvin.
		// FreeBSD coretemp uses TZ_ZEROC = 2731.
		celsius = float64(v-2731) / 10.0
	}

	// Reject implausible readings rather than reporting
	// corrupted values as temperatures.
	if celsius < -100 || celsius > 200 {
		return 0, false
	}

	return celsius, true
}

func sysctlTemperature(name string) (float64, bool) {
	v, err := unix.SysctlUint32(name)
	if err != nil {
		return 0, false
	}
	return kelvinToCelsius(v)
}

func TemperaturesWithContext(ctx context.Context) ([]TemperatureStat, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	var ret []TemperatureStat

	// 1. CPU core temperatures via dev.cpu.%d.temperature
	if ncpu, err := unix.SysctlUint32("hw.ncpu"); err == nil {
		for i := 0; i < int(ncpu); i++ {
			temp, ok := sysctlTemperature(fmt.Sprintf("dev.cpu.%d.temperature", i))
			if !ok {
				continue
			}

			var crit float64
			if tjmax, ok := sysctlTemperature(fmt.Sprintf("dev.cpu.%d.coretemp.tjmax", i)); ok {
				crit = tjmax
			}

			ret = append(ret, TemperatureStat{
				SensorKey:   fmt.Sprintf("cpu%d", i),
				Temperature: temp,
				Critical:    crit,
			})
		}
	}

	// 2. ACPI thermal zones via hw.acpi.thermal.tz%d.temperature
	for i := 0; ; i++ {
		v, err := unix.SysctlUint32(fmt.Sprintf("hw.acpi.thermal.tz%d.temperature", i))
		if err != nil {
			break
		}
		temp, ok := kelvinToCelsius(v)
		if !ok {
			continue
		}

		var high float64
		if hot, ok := sysctlTemperature(fmt.Sprintf("hw.acpi.thermal.tz%d._HOT", i)); ok {
			high = hot
		}

		var crit float64
		if crt, ok := sysctlTemperature(fmt.Sprintf("hw.acpi.thermal.tz%d._CRT", i)); ok {
			crit = crt
		}

		ret = append(ret, TemperatureStat{
			SensorKey:   fmt.Sprintf("acpi_tz%d", i),
			Temperature: temp,
			High:        high,
			Critical:    crit,
		})
	}

	if len(ret) == 0 {
		return []TemperatureStat{}, common.ErrNotImplementedError
	}

	return ret, nil
}
