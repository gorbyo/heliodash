// Portions derived from SPDG/srne-inverter-to-mqtt, Copyright 2026 Tomasz Skręt / SPDG (Apache-2.0).
// Modified for HelioDash; Copyright 2026 Oleh Horbachov (gorbyo), licensed under AGPL-3.0-only or commercial license (see LICENSE, NOTICE, COMMERCIAL.md).

package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/gorbyo/heliodash/internal/config"
	modbussvc "github.com/gorbyo/heliodash/internal/modbus"
)

func main() {
	port := flag.String("port", "", "Serial port path, tcp://host:port, esphome://proxy:6053 or a Bluetooth adapter such as hci0")
	networkProtocol := flag.String("network-protocol", "rtu", "Modbus transport: rtu, rtu_over_tcp, modbus_tcp, solarman_v5, esphome_ble, or bluez_ble")
	slave := flag.Int("slave", 1, "Modbus slave ID; 0 only over Bluetooth")
	baud := flag.Int("baud", 9600, "Baud rate")
	timeout := flag.Duration("timeout", 2*time.Second, "Serial timeout")
	address := flag.Int("address", 0x0100, "First register address")
	count := flag.Int("count", 1, "Register count")
	input := flag.Bool("input", false, "Read input registers (function 4) instead of holding registers")
	bleAddress := flag.String("ble-address", "", "Bluetooth address of the device, for esphome_ble and bluez_ble")
	loggerSerial := flag.Uint("logger-serial", 0, "Serial number of the Solarman data logger, for solarman_v5")
	flag.Parse()

	if strings.TrimSpace(*port) == "" {
		log.Fatal("port is required")
	}

	serial := config.DefaultSerial()
	serial.Port = *port
	serial.NetworkProtocol = *networkProtocol
	serial.BaudRate = *baud
	serial.Timeout = config.Duration{Duration: *timeout}
	serial.BLEAddress = *bleAddress
	if *loggerSerial > 0xFFFFFFFF {
		log.Fatal("logger-serial must fit in 32 bits")
	}
	serial.LoggerSerial = uint32(*loggerSerial)
	// The key comes from the environment so it stays out of the shell
	// history and the process list.
	serial.APIKey = os.Getenv("ESPHOME_API_KEY")
	if err := serial.Validate(); err != nil {
		log.Fatal(err)
	}
	mode, _ := serial.ConnectionMode()
	minSlave := 1
	if mode.IsBluetooth() {
		minSlave = 0
	}
	if *slave < minSlave || *slave > 247 {
		log.Fatalf("slave must be between %d and 247", minSlave)
	}

	client, closer, err := modbussvc.OpenClient(serial, uint8(*slave))
	if err != nil {
		log.Fatalf("connect failed: %v", err)
	}
	defer closer.Close()

	start := time.Now()
	read := client.ReadHoldingRegisters
	if *input {
		read = client.ReadInputRegisters
	}
	data, err := read(uint16(*address), uint16(*count))
	elapsed := time.Since(start)
	if err != nil {
		log.Fatalf("read failed after %s: %v", elapsed.Round(time.Millisecond), err)
	}

	fmt.Printf("ok port=%s mode=%s slave=%d address=0x%04X count=%d elapsed=%s bytes=% X\n",
		*port, mode, *slave, *address, *count, elapsed.Round(time.Millisecond), data)
}
