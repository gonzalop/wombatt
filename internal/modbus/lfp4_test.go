package modbus

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"io"
	"strings"
	"testing"

	"wombatt/internal/common"
)

// test data from examples in https://eg4electronics.com/backend/wp-content/uploads/2023/04/EG4_LifePower4_Communication_Protocol.pdf
// TestLFP4Request test the raw requests content.
func TestLFP4Request(t *testing.T) {
	tests := []struct {
		id   uint8
		cid2 uint8
		req  string
	}{
		{
			id:   1,
			cid2: 0x42, // Get analog value, fixed point
			req:  "7e323030313441343230303030464441320d",
		},
		{
			id:   1,
			cid2: 0x44, // Get alarm information
			req:  "7e323030313441343430303030464441300d",
		},
	}
	for tid, tt := range tests {
		req, err := hex.DecodeString(tt.req)
		if err != nil {
			t.Fatalf("malformed request string in test %d: %s", tid, tt.req)
		}
		data := buildReadRequestLFP4Frame(tt.id, tt.cid2)
		if !bytes.Equal(data, req) {
			t.Errorf("test %d got '%s'; want '%s'", tid, hex.EncodeToString(data), tt.req)
		}
	}
}

// test data from examples in https://eg4electronics.com/backend/wp-content/uploads/2023/04/EG4_LifePower4_Communication_Protocol.pdf
// TestLFP4Response tests the raw response contents before being processed by ReadHoldingRegisters.
func TestLFP4Response(t *testing.T) {
	tests := []struct {
		id   uint8
		cid2 uint8
		resp string
	}{
		{
			id:   1,
			cid2: 0x42, // Get analog value, fixed point
			resp: "7e32303031344130304130434130313031313030433534304338313043383130433832304338313043383130433831304338313043383230433832304338323043383230433832304338323043383230433745303430424344304243443042434430424344304244373042443730303030313346443030303032373130303030303046303030303030363430433832304335343030324530424344304243443030303030303135303030303030334330303030303030413030303030303144303030303030303030303030303030303030303230303144443330300d",
		},
		{
			id:   1,
			cid2: 0x44, // Get alarm information
			resp: "7e323030313441303037303534303130313130303030303030303030303030303030303030303030303030303030303030303030343030303030303030303030303030303030393030303030303030303030313033303030303030303030303030454443340d",
		},
	}
	for tid, tt := range tests {
		resp, err := hex.DecodeString(tt.resp)
		if err != nil {
			t.Fatalf("malformed response string in test %d: %s", tid, tt.resp)
		}
		port := common.NewTestPort(bytes.NewReader(resp), io.Discard, 0)
		reader, _ := Reader(port, "lifepower4", "")
		lfp4, ok := reader.(*LFP4)
		if !ok {
			t.Fatalf("wrong reader type: got %T want *LFP4", lfp4)
		}
		data, err := lfp4.ReadResponse(1)
		if err != nil {
			t.Errorf("test got error %v", err)
		} else if !bytes.Equal(data, resp) {
			t.Errorf("test %d got \n'%s'; want \n'%s'", tid, hex.EncodeToString(data), tt.resp)
		}
	}
}

// test data from examples in https://eg4electronics.com/backend/wp-content/uploads/2023/04/EG4_LifePower4_Communication_Protocol.pdf
// TestLFP4Response tests the raw response contents before being processed by ReadHoldingRegisters.
func TestLFP4ReadHoldingRegisters(t *testing.T) {
	tests := []struct {
		id       uint8
		cid2     uint8
		rawResp  string
		dataResp string
		errText  string
	}{
		{
			id:       1,
			cid2:     0x42, // Get analog value, fixed point
			rawResp:  "7e32303031344130304130434130313031313030433534304338313043383130433832304338313043383130433831304338313043383230433832304338323043383230433832304338323043383230433745303430424344304243443042434430424344304244373042443730303030313346443030303032373130303030303046303030303030363430433832304335343030324530424344304243443030303030303135303030303030334330303030303030413030303030303144303030303030303030303030303030303030303230303144443330300d",
			dataResp: "30313031313030433534304338313043383130433832304338313043383130433831304338313043383230433832304338323043383230433832304338323043383230433745303430424344304243443042434430424344304244373042443730303030313346443030303032373130303030303046303030303030363430433832304335343030324530424344304243443030303030303135303030303030334330303030303030413030303030303144303030303030303030303030303030303030303230303144",
		},
		{
			id:       1,
			cid2:     0x44, // Get alarm information
			rawResp:  "7e323030313441303037303534303130313130303030303030303030303030303030303030303030303030303030303030303030343030303030303030303030303030303030393030303030303030303030313033303030303030303030303030454443340d",
			dataResp: "303130313130303030303030303030303030303030303030303030303030303030303030303030343030303030303030303030303030303030393030303030303030303030313033303030303030303030303030",
		},
		{
			id:      3,
			cid2:    0x42,
			rawResp: "7e323030333441303430303030",
			errText: "invalid CID2",
		},
		{
			id:      3,
			cid2:    0x42,
			rawResp: "7e323030333441303830303030",
			errText: "unknown error code 0x08",
		},
	}
	for tid, tt := range tests {
		rawResp, err := hex.DecodeString(tt.rawResp)
		if err != nil {
			t.Fatalf("malformed raw response string in test %d: %s", tid, tt.rawResp)
		}
		port := common.NewTestPort(bytes.NewReader(rawResp), io.Discard, 0)
		lfp4, _ := Reader(port, "lifepower4", "")
		// dataResp needs double decoding: one from the test data to rawData and one from that to actual binary data
		// which is what ReadHoldingRegisters returns.
		dataResp, err := hex.DecodeString(tt.dataResp)
		if err != nil {
			t.Fatalf("malformed data response string in test %d: %s", tid, tt.dataResp)
		}
		dataResp, err = hex.DecodeString(string(dataResp))
		if err != nil {
			t.Fatalf("malformed decoded data response string in test %d: %s", tid, tt.dataResp)
		}
		data, err := lfp4.ReadHoldingRegisters(tt.id, 0, tt.cid2)
		if err != nil {
			if tt.errText != err.Error() {
				t.Errorf("test got error '%v', expected '%v'", err, tt.errText)
			}
		} else if !bytes.Equal(data, dataResp) {
			t.Errorf("test %d got \n'%s'; want \n'%s'", tid, hex.EncodeToString(data), hex.EncodeToString(dataResp))
		}
	}
}

func makeLFP4Frame(prefix string) []byte {
	b := []byte(prefix)
	return append(b, fmt.Sprintf("%04X\r", lfp4Checksum(b))...)
}

func TestLFP4ResponseErrors(t *testing.T) {
	tests := []struct {
		name    string
		id      uint8
		raw     []byte
		wantErr string
	}{
		{
			name:    "wrong battery ID",
			id:      2,
			raw:     makeLFP4Frame("~20014A000000"),
			wantErr: "unexpected battery id: got 1, want 2",
		},
		{
			name:    "bad SOI",
			id:      1,
			raw:     makeLFP4Frame("!20014A000000"),
			wantErr: "invalid SOI",
		},
		{
			name:    "bad LCHKSUM",
			id:      1,
			raw:     makeLFP4Frame("~20014A00F000"),
			wantErr: "LCHKSUM error",
		},
		{
			name:    "bad CHKSUM",
			id:      1,
			raw:     []byte("~20014A0000000000\r"),
			wantErr: "CHKSUM error",
		},
		{
			name:    "truncated body",
			id:      1,
			raw:     []byte("~20014A00E00200"),
			wantErr: "unexpected EOF",
		},
		{
			name:    "invalid hex payload",
			id:      1,
			raw:     makeLFP4Frame("~20014A00E002ZZ"),
			wantErr: "error decoding ascii data",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			port := common.NewTestPort(bytes.NewReader(tc.raw), io.Discard, 0)
			r, err := Reader(port, "lifepower4", "")
			if err != nil {
				t.Fatal(err)
			}
			_, err = r.ReadHoldingRegisters(tc.id, 0, 0x42)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("got error %q, want substring %q", err.Error(), tc.wantErr)
			}
		})
	}
}
