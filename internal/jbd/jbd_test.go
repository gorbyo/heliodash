// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package jbd

import (
	"encoding/hex"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// Answers printed in JBD's protocol document.
const (
	infoAnswer = "DD 03 00 1B 17 00 00 00 02 D0 03 E8 00 00 20 78 00 00 00 00 00 00 10 48 03 0F 02 0B 76 0B 82 FB FF 77"
	// dischargeAnswer is the worked example with a current of -20.12 A.
	dischargeAnswer = "DD 03 00 1F 19 DF F8 24 0D A5 0F A0 00 02 24 91 00 00 00 00 00 00 12 57 03 11 04 0B 98 0B A9 0B 96 0B 97 F8 9A 77"
	cellsAnswer     = "DD 04 00 1E 0F 66 0F 63 0F 63 0F 64 0F 3E 0F 63 0F 37 0F 5B 0F 65 0F 3B 0F 63 0F 63 0F 3C 0F 66 0F 3D F9 F9 77"
	versionAnswer   = "DD 05 00 0A 30 31 32 33 34 35 36 37 38 39 FD E9 77"
)

func unhex(t *testing.T, text string) []byte {
	t.Helper()
	data, err := hex.DecodeString(strings.ReplaceAll(text, " ", ""))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func answerData(t *testing.T, text string, command Command) []byte {
	t.Helper()
	data, complete, err := Answer(unhex(t, text), command)
	if err != nil || !complete {
		t.Fatalf("Answer: complete %v, error %v", complete, err)
	}
	return data
}

func TestRequestMatchesDocument(t *testing.T) {
	for command, want := range map[Command]string{
		CommandInfo:    "DD A5 03 00 FF FD 77",
		CommandCells:   "DD A5 04 00 FF FC 77",
		CommandVersion: "DD A5 05 00 FF FB 77",
	} {
		if got := Request(command); !reflect.DeepEqual(got, unhex(t, want)) {
			t.Errorf("Request(0x%02X) = % X, want %s", byte(command), got, want)
		}
	}
}

func TestParseInfo(t *testing.T) {
	got, err := ParseInfo(answerData(t, infoAnswer, CommandInfo))
	if err != nil {
		t.Fatal(err)
	}
	want := Info{
		Voltage: 58.88, RemainingCapacity: 7.2, NominalCapacity: 10, SOC: 72,
		ChargeOn: true, DischargeOn: true, Cells: 15, Temperatures: []float64{20.3, 21.5},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestParseInfoDischarging(t *testing.T) {
	got, err := ParseInfo(answerData(t, dischargeAnswer, CommandInfo))
	if err != nil {
		t.Fatal(err)
	}
	want := Info{
		Voltage: 66.23, Current: -20.12, RemainingCapacity: 34.93, NominalCapacity: 40, Cycles: 2, SOC: 87,
		ChargeOn: true, DischargeOn: true, Cells: 17, Temperatures: []float64{23.7, 25.4, 23.5, 23.6},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestParseInfoLargeUnits(t *testing.T) {
	data := answerData(t, dischargeAnswer, CommandInfo)
	data[20] |= switchLargeUnits
	got, err := ParseInfo(data)
	if err != nil {
		t.Fatal(err)
	}
	if got.Current != -201.2 || got.RemainingCapacity != 349.3 || got.NominalCapacity != 400 || got.Voltage != 66.23 {
		t.Errorf("got %+v", got)
	}
}

func TestParseInfoRefusesShortData(t *testing.T) {
	data := answerData(t, infoAnswer, CommandInfo)
	for n := range data {
		if _, err := ParseInfo(data[:n]); err == nil {
			t.Errorf("%d of %d bytes accepted", n, len(data))
		}
	}
}

func TestParseCells(t *testing.T) {
	cells, err := ParseCells(answerData(t, cellsAnswer, CommandCells))
	if err != nil {
		t.Fatal(err)
	}
	if len(cells) != 15 || cells[0] != 3.942 || cells[14] != 3.901 {
		t.Errorf("got %v", cells)
	}
	for _, bad := range [][]byte{nil, {0x0F}, {0x0F, 0x66, 0x0F}} {
		if _, err := ParseCells(bad); err == nil {
			t.Errorf("% X accepted", bad)
		}
	}
}

func TestAnswerVersion(t *testing.T) {
	if got := string(answerData(t, versionAnswer, CommandVersion)); got != "0123456789" {
		t.Errorf("got %q", got)
	}
}

func TestAnswerInPieces(t *testing.T) {
	frame := unhex(t, infoAnswer)
	for n := range frame {
		if _, complete, err := Answer(frame[:n], CommandInfo); complete || err != nil {
			t.Fatalf("%d of %d bytes: complete %v, error %v", n, len(frame), complete, err)
		}
	}
}

func TestAnswerPassesOverOtherBytes(t *testing.T) {
	damaged := unhex(t, infoAnswer)
	damaged[5] ^= 1
	received := append([]byte{0x00, frameStart, 0x03, 0x00, 0xFF}, unhex(t, cellsAnswer)...)
	received = append(received, damaged...)
	if _, complete, _ := Answer(received, CommandInfo); complete {
		t.Fatal("a damaged answer was taken")
	}
	received = append(received, unhex(t, infoAnswer)...)
	data, complete, err := Answer(received, CommandInfo)
	if err != nil || !complete || !reflect.DeepEqual(data, answerData(t, infoAnswer, CommandInfo)) {
		t.Errorf("data % X, complete %v, error %v", data, complete, err)
	}
}

func TestAnswerRefused(t *testing.T) {
	_, complete, err := Answer(unhex(t, "DD 03 80 00 FF 80 77"), CommandInfo)
	var refused *StatusError
	if !complete || !errors.As(err, &refused) || refused.Status != 0x80 {
		t.Errorf("complete %v, error %v", complete, err)
	}
}
