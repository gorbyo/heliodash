// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package rfn

import (
	"encoding/hex"
	"testing"
)

// What the CAN/RS485 port of two GSL051100A answered on 2027-01-02.
const (
	polledValues = "374511004600f04db000c55c0100ff780000cfa1243c0524b827100272625e0200100cf00cf20cf20cf00cf10cf40cf50cf50cf70cf40cf40cf50cf50cf40cf20cf6040b4d0b560b560b55010b31010b40b992fcdde1d20d"
	polledStatus = "3745110146003049b100c55c0101100000000000000000000000000000000004000000000100010000000000000000dafbffffc100000000000000000000000000000000000000000000c803e84bcf332df5840d"
)

func TestQuestions(t *testing.T) {
	values, _ := hex.DecodeString(polledValues)
	status, _ := hex.DecodeString(polledStatus)
	both := append(append([]byte{}, values...), status...)

	got, ok := AskValues.Answer(both, 0)
	if !ok || int16(got[regCurrent]) != -136 || got[regVoltage] != 5315 || got[regRemaining] != 9276 || got[regCycles] != 626 || got[regCells] != 3312 {
		t.Errorf("values = %v, %t", got, ok)
	}
	got, ok = AskStatus.Answer(both, 1)
	if !ok || got[regChargeLimit] != 200 || got[regDischargeLimit] != 1000 {
		t.Errorf("limits = %v, %t", got, ok)
	}
	// Another battery's answer is not this one's.
	if _, ok := AskValues.Answer(both, 1); ok {
		t.Error("battery 0 answered for battery 1")
	}
	if _, ok := AskStatus.Answer(status[:len(status)-1], 1); ok {
		t.Error("a part of an answer was taken")
	}
	if got := hex.EncodeToString(AskStatus.Request(0)); got != "3745110046b10000fef80d" {
		t.Errorf("request = %s", got)
	}
	if _, ok := QuestionAt(37); ok {
		t.Error("the voltage to charge at has a question")
	}
}
