package smpp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"testing"
	"time"

	"github.com/fkgi/sms"
)

func TestPDUFrameRoundTrip(t *testing.T) {
	want := message{
		id:   SubmitSm,
		stat: StatSysErr,
		seq:  42,
		body: []byte{0x01, 0x02, 0x03},
	}

	var wire bytes.Buffer
	writer := bufio.NewReadWriter(bufio.NewReader(&wire), bufio.NewWriter(&wire))
	if err := writePDU(writer, want); err != nil {
		t.Fatalf("writePDU() error = %v", err)
	}

	reader := bufio.NewReadWriter(bufio.NewReader(&wire), bufio.NewWriter(io.Discard))
	got, err := readPDU(reader)
	if err != nil {
		t.Fatalf("readPDU() error = %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("readPDU() = %#v, want %#v", got, want)
	}
}

func TestReadPDURejectsInvalidAndTruncatedFrames(t *testing.T) {
	tests := []struct {
		name string
		wire []byte
	}{
		{name: "short header", wire: []byte{0, 0, 0, 15}},
		{name: "truncated command id", wire: []byte{0, 0, 0, 16, 0}},
		{name: "truncated body", wire: []byte{
			0, 0, 0, 17,
			0, 0, 0, 4,
			0, 0, 0, 0,
			0, 0, 0, 1,
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader := bufio.NewReadWriter(bufio.NewReader(bytes.NewReader(tt.wire)), bufio.NewWriter(io.Discard))
			if _, err := readPDU(reader); err == nil {
				t.Fatal("readPDU() error = nil, want an error")
			}
		})
	}
}

func TestSubmitSMRoundTrip(t *testing.T) {
	want := &SubmitSM{smPDU: smPDU{
		SvcType:              "sms",
		Src:                  sms.Address{TON: 1, NPI: 1},
		Dst:                  sms.Address{TON: 1, NPI: 1},
		ProtocolId:           2,
		PriorityFlag:         1,
		ScheduleDeliveryTime: "260101000000000+",
		ValidityPeriod:       "260102000000000+",
		RegisteredDelivery: registeredDelivery{
			Receipt:           ReceiptOnAll,
			DeliveryAck:       true,
			ManualUserAck:     true,
			IntermediateNotif: true,
		},
		ReplaceIfPresentFlag: true,
		DataCoding:           3,
		SmDefaultMsgId:       4,
		ShortMessage:         UserData{Text: "hello"},
		Param:                OptionalParameters{0x0204: {0x01, 0x02}},
	}}
	want.Src.SetAddr("1234")
	want.Dst.SetAddr("5678")

	got := &SubmitSM{}
	if err := got.Unmarshal(want.Marshal(0x34)); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("round trip = %#v, want %#v", got, want)
	}
}

func TestReportConversions(t *testing.T) {
	scts := time.Date(2026, time.December, 25, 15, 0, 0, 0, time.UTC)

	t.Run("SMPP status to SMS report", func(t *testing.T) {
		tests := []struct {
			name    string
			status  StatusCode
			wantFCS byte
			wantCS  byte
		}{
			{name: "success", status: StatOK, wantFCS: 0x00, wantCS: 0x00},
			{name: "message queue full", status: StatMsgQFul, wantFCS: 0xD3, wantCS: 0x16},
			{name: "throttled", status: StatThrottled, wantFCS: 0xC0, wantCS: 0x2A},
			{name: "system error", status: StatSysErr, wantFCS: 0xC2, wantCS: 0x7F},
			{name: "invalid destination address", status: StatInvDstAdr, wantFCS: 0xC3, wantCS: 0x01},
			{name: "replace rejected", status: StatInvSubRep, wantFCS: 0x82, wantCS: 0x15},
			{name: "replace failed", status: StatReplaceFail, wantFCS: 0x82, wantCS: 0x15},
			{name: "unmapped source address", status: StatInvSrcAdr, wantFCS: 0xFF, wantCS: 0x7F},
			{name: "unmapped optional parameter stream", status: StatInvOptParStream, wantFCS: 0xFF, wantCS: 0x7F},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				deliver := DeliverReportAtoP(tt.status)
				if deliver.FCS != tt.wantFCS || deliver.CS != tt.wantCS {
					t.Errorf("DeliverReportAtoP() FCS/CS = %#02x/%#02x, want %#02x/%#02x", deliver.FCS, deliver.CS, tt.wantFCS, tt.wantCS)
				}

				submit := SubmitReportAtoP(tt.status, scts)
				if submit.FCS != tt.wantFCS || submit.CS != tt.wantCS {
					t.Errorf("SubmitReportAtoP() FCS/CS = %#02x/%#02x, want %#02x/%#02x", submit.FCS, submit.CS, tt.wantFCS, tt.wantCS)
				}
				if !submit.SCTS.Equal(scts) {
					t.Errorf("SubmitReportAtoP() SCTS = %v, want %v", submit.SCTS, scts)
				}
			})
		}
	})

	t.Run("SMS report to SMPP status", func(t *testing.T) {
		tests := []struct {
			name        string
			fcs         byte
			cs          byte
			wantDeliver StatusCode
			wantSubmit  StatusCode
		}{
			{name: "success", fcs: 0x00, wantDeliver: StatOK, wantSubmit: StatOK},
			{name: "replace rejected", fcs: 0x82, wantDeliver: StatSysErr, wantSubmit: StatInvSubRep},
			{name: "system failure", fcs: 0xC2, wantDeliver: StatSysErr, wantSubmit: StatSysErr},
			{name: "invalid SME address", fcs: 0xC3, wantDeliver: StatInvDstAdr, wantSubmit: StatInvDstAdr},
			{name: "service center busy", fcs: 0xC0, wantDeliver: StatThrottled, wantSubmit: StatThrottled},
			{name: "memory capacity exceeded", fcs: 0xD3, wantDeliver: StatMsgQFul, wantSubmit: StatMsgQFul},
			{name: "TP-FCS takes precedence", fcs: 0xC2, cs: 0x16, wantDeliver: StatSysErr, wantSubmit: StatSysErr},
			{name: "unmapped FCS", fcs: 0xD4, wantDeliver: StatSysErr, wantSubmit: StatSubmitFail},
			{name: "destination cause", fcs: 0xFF, cs: 0x01, wantDeliver: StatInvDstAdr, wantSubmit: StatInvDstAdr},
			{name: "memory cause", fcs: 0xFF, cs: 0x16, wantDeliver: StatMsgQFul, wantSubmit: StatMsgQFul},
			{name: "congestion cause", fcs: 0xFF, cs: 0x2A, wantDeliver: StatThrottled, wantSubmit: StatThrottled},
			{name: "unspecified TP failure", fcs: 0xFF, wantDeliver: StatSysErr, wantSubmit: StatSubmitFail},
			{name: "unmapped TP failure", fcs: 0x42, wantDeliver: StatSysErr, wantSubmit: StatSubmitFail},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				if status := DeliverReportPtoA(sms.DeliverReport{FCS: tt.fcs, CS: tt.cs}); status != tt.wantDeliver {
					t.Errorf("DeliverReportPtoA() = %v, want %v", status, tt.wantDeliver)
				}
				if status := SubmitReportPtoA(sms.SubmitReport{FCS: tt.fcs, CS: tt.cs}); status != tt.wantSubmit {
					t.Errorf("SubmitReportPtoA() = %v, want %v", status, tt.wantSubmit)
				}
			})
		}
	})
}

func TestStatusReportStatusConversion(t *testing.T) {
	tests := []struct {
		name       string
		state      byte
		wantStatus byte
	}{
		{name: "delivered", state: 0x02, wantStatus: 0x00},
		{name: "expired", state: 0x03, wantStatus: 0x46},
		{name: "deleted", state: 0x04, wantStatus: 0x48},
		{name: "undeliverable", state: 0x05, wantStatus: 0x45},
		{name: "rejected", state: 0x08, wantStatus: 0x63},
		{name: "unknown", state: 0x07, wantStatus: 0x01},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := DeliverSM{
				smPDU: smPDU{
					Param: OptionalParameters{0x0427: {tt.state}},
				},
			}
			report, _ := ReportAtoP(input, 1, time.Time{}, time.Time{})
			if report.ST != tt.wantStatus {
				t.Errorf("ReportAtoP() ST = %#02x, want %#02x", report.ST, tt.wantStatus)
			}

			out := ReportPtoA(sms.StatusReport{
				ST:  tt.wantStatus,
				DCS: sms.UnmarshalDataCoding(0),
			}, sms.Address{})
			if state := out.Param[0x0427]; len(state) != 1 || state[0] != tt.state {
				t.Errorf("ReportPtoA() message_state = %v, want [%#02x]", state, tt.state)
			}
		})
	}
}

func TestStatusReportStatusFromReceiptText(t *testing.T) {
	tests := []struct {
		text       string
		wantStatus byte
	}{
		{text: "id:abc stat:DELIVRD err:000", wantStatus: 0x00},
		{text: "id:abc stat: EXPIRED err:000", wantStatus: 0x46},
		{text: "id:abc stat:DELETED err:000", wantStatus: 0x48},
		{text: "id:abc stat:UNDELIV err:000", wantStatus: 0x45},
		{text: "id:abc stat:REJECTD err:000", wantStatus: 0x63},
		{text: "id:abc stat:ACCEPTD err:000", wantStatus: 0x01},
	}
	for _, tt := range tests {
		input := DeliverSM{smPDU: smPDU{ShortMessage: UserData{Text: tt.text}}}
		report, _ := ReportAtoP(input, 1, time.Time{}, time.Time{})
		if report.ST != tt.wantStatus {
			t.Errorf("ReportAtoP(%q) ST = %#02x, want %#02x", tt.text, report.ST, tt.wantStatus)
		}
	}
}

func TestDataSMRoundTrip(t *testing.T) {
	want := &DataSM{
		SvcType:    "sms",
		Src:        sms.Address{TON: 1, NPI: 1},
		Dst:        sms.Address{TON: 1, NPI: 1},
		DataCoding: 3,
		Param: OptionalParameters{
			0x0204: {0x01, 0x02},
		},
	}
	want.Src.SetAddr("1234")
	want.Dst.SetAddr("5678")

	got := &DataSM{}
	if err := got.Unmarshal(want.Marshal(0x34)); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("round trip = %#v, want %#v", got, want)
	}
}

func TestBindRequestRoundTrip(t *testing.T) {
	want := &bindReq{
		cmd:        BindTransceiver,
		SystemID:   "client",
		Password:   "secret",
		SystemType: "sms",
		Version:    0x34,
		AddrTON:    1,
		AddrNPI:    1,
		AddrRange:  "123*",
	}
	got := &bindReq{cmd: want.cmd}
	if err := got.Unmarshal(want.Marshal(0x34)); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("round trip = %#v, want %#v", got, want)
	}
}

func TestMakePDUof(t *testing.T) {
	tests := []CommandID{
		GenericNack,
		BindReceiver, BindReceiverResp,
		BindTransmitter, BindTransmitterResp,
		BindTransceiver, BindTransceiverResp,
		SubmitSm, SubmitSmResp,
		DeliverSm, DeliverSmResp,
		Unbind, UnbindResp,
		EnquireLink, EnquireLinkResp,
		DataSm, DataSmResp,
	}
	for _, id := range tests {
		t.Run(id.String(), func(t *testing.T) {
			pdu := MakePDUof(id)
			if pdu == nil {
				t.Fatal("MakePDUof() = nil")
			}
			if got := pdu.CommandID(); got != id {
				t.Errorf("CommandID() = %v, want %v", got, id)
			}
		})
	}
	if pdu := MakePDUof(QuerySm); pdu != nil {
		t.Errorf("MakePDUof(QuerySm) = %T, want nil", pdu)
	}
}

func TestOptionalParametersJSONRoundTrip(t *testing.T) {
	want := OptionalParameters{0x0204: {0x01, 0x02}}
	data, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}

	var got OptionalParameters
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("round trip = %#v, want %#v", got, want)
	}
}

func TestOptionalParametersJSONRejectsInvalidParameter(t *testing.T) {
	tests := []string{
		`{"0x0204":"0102"}`,
		`{"0204":123}`,
		`{"0204":"xyz"}`,
	}
	for _, input := range tests {
		t.Run(input, func(t *testing.T) {
			var params OptionalParameters
			if err := json.Unmarshal([]byte(input), &params); err == nil {
				t.Fatal("Unmarshal() error = nil, want an error")
			}
		})
	}
}

func TestReadCString(t *testing.T) {
	got, err := readCString(bytes.NewBuffer([]byte("value\x00tail")))
	if err != nil {
		t.Fatalf("readCString() error = %v", err)
	}
	if got != "value" {
		t.Errorf("readCString() = %q, want %q", got, "value")
	}

	_, err = readCString(bytes.NewBufferString("unterminated"))
	if !errors.Is(err, io.EOF) {
		t.Errorf("readCString() error = %v, want %v", err, io.EOF)
	}
}
