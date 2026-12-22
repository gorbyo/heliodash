// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

package esphome

import (
	"fmt"

	"google.golang.org/protobuf/encoding/protowire"
)

// Message types of the ESPHome native API used here, from api.proto.
const (
	msgHelloRequest                        = 1
	msgHelloResponse                       = 2
	msgAuthenticationRequest               = 3
	msgDisconnectRequest                   = 5
	msgDisconnectResponse                  = 6
	msgPingRequest                         = 7
	msgPingResponse                        = 8
	msgDeviceInfoRequest                   = 9
	msgDeviceInfoResponse                  = 10
	msgSubscribeBLEAdvertisementsRequest   = 66
	msgBluetoothDeviceRequest              = 68
	msgBluetoothDeviceConnectionResponse   = 69
	msgBluetoothGATTGetServicesRequest     = 70
	msgBluetoothGATTGetServicesResponse    = 71
	msgBluetoothGATTGetServicesDone        = 72
	msgBluetoothGATTWriteRequest           = 75
	msgBluetoothGATTWriteDescriptorRequest = 77
	msgBluetoothGATTNotifyRequest          = 78
	msgBluetoothGATTNotifyDataResponse     = 79
	msgBluetoothGATTErrorResponse          = 82
	msgBluetoothGATTWriteResponse          = 83
	msgBluetoothGATTNotifyResponse         = 84
	msgBluetoothLERawAdvertisements        = 93
)

// Bluetooth proxy feature flags of DeviceInfoResponse.
const (
	featureActiveConnections = 1 << 1
	featureRemoteCaching     = 1 << 2
)

// BluetoothDeviceRequest types.
const (
	requestDisconnect            = 2
	requestConnectV3WithoutCache = 5
)

const subscribeRawAdvertisements = 1

// apiVersion is the API version this client speaks.
const (
	apiVersionMajor = 1
	apiVersionMinor = 10
)

// fields is a decoded protobuf message: the values of each field number in
// order. Varints and fixed values are numbers; length-delimited values are
// byte strings, also for packed repeated numbers.
type fields map[protowire.Number][]any

func decodeFields(b []byte) (fields, error) {
	out := fields{}
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return nil, fmt.Errorf("esphome: bad protobuf tag: %w", protowire.ParseError(n))
		}
		b = b[n:]
		var value any
		switch typ {
		case protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			n, value = m, v
		case protowire.Fixed32Type:
			v, m := protowire.ConsumeFixed32(b)
			n, value = m, uint64(v)
		case protowire.Fixed64Type:
			v, m := protowire.ConsumeFixed64(b)
			n, value = m, v
		case protowire.BytesType:
			v, m := protowire.ConsumeBytes(b)
			n, value = m, v
		default:
			n = protowire.ConsumeFieldValue(num, typ, b)
		}
		if n < 0 {
			return nil, fmt.Errorf("esphome: bad protobuf field %d: %w", num, protowire.ParseError(n))
		}
		b = b[n:]
		if value != nil {
			out[num] = append(out[num], value)
		}
	}
	return out, nil
}

func (f fields) uint(num protowire.Number) uint64 {
	values := f[num]
	if len(values) == 0 {
		return 0
	}
	v, _ := values[len(values)-1].(uint64)
	return v
}

func (f fields) bool(num protowire.Number) bool { return f.uint(num) != 0 }

func (f fields) sint(num protowire.Number) int64 { return protowire.DecodeZigZag(f.uint(num)) }

func (f fields) bytes(num protowire.Number) []byte {
	values := f[num]
	if len(values) == 0 {
		return nil
	}
	v, _ := values[len(values)-1].([]byte)
	return v
}

func (f fields) string(num protowire.Number) string { return string(f.bytes(num)) }

// messages returns every length-delimited value of a field, the embedded
// messages of a repeated message field.
func (f fields) messages(num protowire.Number) [][]byte {
	var out [][]byte
	for _, v := range f[num] {
		if b, ok := v.([]byte); ok {
			out = append(out, b)
		}
	}
	return out
}

// uints returns a repeated number field, packed or not.
func (f fields) uints(num protowire.Number) []uint64 {
	var out []uint64
	for _, v := range f[num] {
		switch v := v.(type) {
		case uint64:
			out = append(out, v)
		case []byte:
			for len(v) > 0 {
				n, m := protowire.ConsumeVarint(v)
				if m < 0 {
					return out
				}
				out = append(out, n)
				v = v[m:]
			}
		}
	}
	return out
}

// builder encodes a protobuf message.
type builder []byte

func (b builder) uint(num protowire.Number, v uint64) builder {
	if v == 0 {
		return b
	}
	b = protowire.AppendTag(b, num, protowire.VarintType)
	return protowire.AppendVarint(b, v)
}

func (b builder) bool(num protowire.Number, v bool) builder {
	if !v {
		return b
	}
	return b.uint(num, 1)
}

func (b builder) bytes(num protowire.Number, v []byte) builder {
	if len(v) == 0 {
		return b
	}
	b = protowire.AppendTag(b, num, protowire.BytesType)
	return protowire.AppendBytes(b, v)
}

func (b builder) string(num protowire.Number, v string) builder { return b.bytes(num, []byte(v)) }
