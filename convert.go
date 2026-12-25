package smpp

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/fkgi/sms"
)

func validityPeriodAtoP(s string) sms.ValidityPeriod {
	if len(s) != 16 {
	} else if years, e := strconv.Atoi(s[0:2]); e != nil {
	} else if months, e := strconv.Atoi(s[2:4]); e != nil {
	} else if days, e := strconv.Atoi(s[4:6]); e != nil {
	} else if hours, e := strconv.Atoi(s[6:8]); e != nil {
	} else if mins, e := strconv.Atoi(s[8:10]); e != nil {
	} else if secs, e := strconv.Atoi(s[10:12]); e != nil {
	} else if tenths, e := strconv.Atoi(s[12:13]); e != nil {
	} else if nn, e := strconv.Atoi(s[13:15]); e != nil {
	} else if s[15] == 'R' {
		now := time.Now()
		target := now.AddDate(years, months, days)
		d := target.Sub(now)

		d += time.Duration(hours) * time.Hour
		d += time.Duration(mins) * time.Minute
		d += time.Duration(secs) * time.Second
		d += time.Duration(tenths) * 100 * time.Millisecond

		return sms.ValidityPeriodOf(d, false)
	} else if sign := s[15]; sign == '+' || sign == '-' {
		years = 2000 + years
		offset := nn * 15 * 60
		if sign == '-' {
			offset = -offset
		}
		loc := time.FixedZone("SMPP", offset)

		t := time.Date(years, time.Month(months), days, hours, mins, secs, tenths*100*int(time.Millisecond), loc)

		if t.Year() != years || int(t.Month()) != months || t.Day() != days ||
			t.Hour() != hours || t.Minute() != mins || t.Second() != secs {
			return nil
		}
		return sms.NewAbsoluteVP(t)
	}
	return nil
}

func validityPeriodPtoA(vp sms.ValidityPeriod) string {
	switch vp.(type) {
	case nil:
		return ""
	case sms.VPAbsolute:
		t := vp.ExpireTime(time.Time{})
		year := t.Year()
		if year < 2000 || year > 2099 {
			return ""
		}

		_, offset := t.Zone()
		sign := '+'
		if offset < 0 {
			sign = '-'
			offset = -offset
		}
		if offset%(15*60) != 0 {
			return ""
		}

		nn := offset / (15 * 60)
		if nn > 99 {
			return ""
		}

		return fmt.Sprintf("%02d%02d%02d%02d%02d%02d%01d%02d%c",
			year%100,
			int(t.Month()),
			t.Day(),
			t.Hour(),
			t.Minute(),
			t.Second(),
			t.Nanosecond()/int(100*time.Millisecond),
			nn,
			sign)
	default:
		d := vp.Duration()
		if d <= 0 {
			return ""
		}

		totalTenths := int64(d / (100 * time.Millisecond))
		totalSec := totalTenths / 10
		totalMin := totalSec / 60
		totalHour := totalMin / 60
		days := totalHour / 24
		if days > 99 {
			return ""
		}

		return fmt.Sprintf("0000%02d%02d%02d%02d%01d00R",
			days,
			totalHour%24,
			totalMin%60,
			totalSec%60,
			totalTenths%10)
	}
}

func dcsAtoP(b byte) sms.DataCoding {
	if (b & 0xC0) != 0xC0 {
		switch b {
		case 0x00, 0x01, 0x03:
			// SMSC Default Alphabet
			// IA5 (CCITT T.50) / ASCII
			// Latin-1 (ISO-8859-1)
			b = 0x00
		case 0x02, 0x04:
			// Octet unspecified (8-bit binary)
			// Octet unspecified (8-bit binary)
			b = 0x04
		case 0x05, 0x06, 0x07, 0x08, 0x09, 0x0A, 0x0D, 0x0E:
			// JIS (X 0208-1990)
			// Cyrillic (ISO-8859-5)
			// Latin/Hebrew (ISO-8859-8)
			// UCS2 (ISO/IEC-10646)
			// Pictogram Encoding
			// ISO-2022-JP (Music Codes)
			// Extended Kanji JIS (X 0212-1990)
			// KS C 5601 (Korean)
			b = 0x08
		default:
			b = 0x00
		}
	}
	return sms.UnmarshalDataCoding(b)
}

func dcsPtoA(d sms.DataCoding) byte {
	if d == nil {
		return 0x00
	}
	b := d.Marshal()
	switch b & 0xC0 {
	case 0xC0:
	case 0x00, 0x40:
		var flg, cls byte
		if (b & 0x10) == 0x10 {
			flg = 0xF0
			cls = b & 0x03
		}
		switch (b >> 2) & 0x03 {
		case 0x00: // GSM 7-bit default alphabet
			b = flg | 0x00 | cls
		case 0x01: // 8-bit data
			b = flg | 0x04 | cls
		case 0x02: // UCS2 (16-bit)
			b = flg | 0x08 | cls
		default:
			b = 0x00
		}
	default:
		b = 0x00
	}
	return b
}

func udAtoP(u UserData) sms.UserData {
	udh := []sms.UserDataHdr{}
	for _, v := range u.UDH {
		h := sms.GenericIEI{
			K: v.Key,
			V: make([]byte, len(v.Val))}
		copy(h.V, v.Val)
		udh = append(udh, h)
	}
	return sms.UserData{Text: u.Text, UDH: udh}
}

func udPtoA(u sms.UserData) UserData {
	udh := []UserDataHdr{}
	for _, v := range u.UDH {
		udh = append(udh, UserDataHdr{
			Key: v.Key(),
			Val: v.Value()})
	}
	return UserData{Text: u.Text, UDH: udh}
}

func stPtoA(s byte) byte {
	switch s {
	case 0x00:
		return 0x02 // DELIVERED
	case 0x01:
		return 0x07 // UNKNOWN
	case 0x46:
		return 0x03 // EXPIRED
	case 0x47, 0x48, 0x49:
		return 0x04 // DELETED
	case 0x63:
		return 0x08 // REJECTED
	}
	if s >= 0x20 && s <= 0x3F {
		return 0x01 // ENROUTE
	}
	if s >= 0x40 && s <= 0x7F {
		return 0x05 // UNDELIVERABLE
	}
	return 0x07 // UNKNOWN
}

func stAtoP(s byte) byte {
	switch s {
	case 0x02: // DELIVERED
		return 0x00
	case 0x03: // EXPIRED
		return 0x46
	case 0x04: // DELETED
		return 0x48
	case 0x05: // UNDELIVERABLE
		return 0x45
	case 0x08: // REJECTED
		return 0x63
	default: // SCHEDULED, ENROUTE, ACCEPTED, UNKNOWN, and reserved values
		return 0x01
	}
}

func receiptTextStatus(text string) (byte, bool) {
	fields := strings.Fields(text)
	for i, field := range fields {
		key, value, ok := strings.Cut(field, ":")
		if !ok || !strings.EqualFold(key, "stat") {
			continue
		}
		if value == "" && i+1 < len(fields) {
			value = fields[i+1]
		}
		switch strings.ToUpper(value) {
		case "DELIVRD":
			return 0x00, true
		case "EXPIRED":
			return 0x46, true
		case "DELETED":
			return 0x48, true
		case "UNDELIV":
			return 0x45, true
		case "REJECTD":
			return 0x63, true
		case "ACCEPTD", "ENROUTE", "UNKNOWN":
			return 0x01, true
		}
		return 0, false
	}
	return 0, false
}

func SubmitAtoP(a SubmitSM, mr byte) (p sms.Submit, oa sms.Address) {
	p.RD = a.ReplaceIfPresentFlag
	p.SRR = a.RegisteredDelivery.Receipt == ReceiptOnAll
	p.RP = a.EsmClass.ReplyPath
	p.TMR = mr
	p.DA = a.Dst.Clone()
	p.PID = a.ProtocolId
	p.DCS = dcsAtoP(a.DataCoding)
	p.VP = validityPeriodAtoP(a.ValidityPeriod)
	p.UD = udAtoP(a.ShortMessage)
	// p.SCA sms.Address

	oa = a.Src.Clone()
	return
}

func SubmitPtoA(p sms.Submit, oa sms.Address) (a SubmitSM, mr byte) {
	// a.SvcType string
	a.Src = oa.Clone()
	a.Dst = p.DA.Clone()
	a.EsmClass.Type = DefaultMsg
	a.EsmClass.ReplyPath = p.RP
	a.ProtocolId = p.PID
	// a.PriorityFlag
	// a.ScheduleDeliveryTime
	a.ValidityPeriod = validityPeriodPtoA(p.VP)
	if p.SRR {
		a.RegisteredDelivery.Receipt = ReceiptOnAll
	}
	a.ReplaceIfPresentFlag = p.RD
	a.DataCoding = dcsPtoA(p.DCS)
	// a.SmDefaultMsgId
	a.ShortMessage = udPtoA(p.UD)
	//a.Param
	mr = p.TMR
	return
}

func DeliverAtoP(a DeliverSM) (p sms.Deliver, da sms.Address) {
	if m, ok := a.Param[0x0426]; ok && len(m) == 1 {
		p.MMS = m[0] == 1
	}
	// p.LP bool
	p.SRI = a.RegisteredDelivery.DeliveryAck
	p.RP = a.EsmClass.ReplyPath
	p.OA = a.Src.Clone()
	p.PID = a.ProtocolId
	p.DCS = dcsAtoP(a.DataCoding)
	p.SCTS = time.Now()
	p.UD = udAtoP(a.ShortMessage)
	// p.SCA sms.Address

	da = a.Dst.Clone()
	return
}

func DeliverPtoA(p sms.Deliver, da sms.Address) (a DeliverSM) {
	// a.SvcType string
	a.Src = p.OA.Clone()
	a.Dst = da.Clone()
	a.EsmClass.Type = DefaultMsg
	a.EsmClass.ReplyPath = p.RP
	a.ProtocolId = p.PID
	// a.PriorityFlag
	// a.ScheduleDeliveryTime
	// a.ValidityPeriod string
	// a.RegisteredDelivery registeredDelivery
	// ReplaceIfPresentFlag bool
	a.DataCoding = dcsPtoA(p.DCS)
	// a.SmDefaultMsgId byte
	a.ShortMessage = udPtoA(p.UD)
	// a.Param OptionalParameters
	if p.MMS {
		a.Param = OptionalParameters{}
		a.Param[0x0426] = []byte{1}
	}

	return
}

func ReportAtoP(a DeliverSM, mr byte, scts, dt time.Time) (p sms.StatusReport, da sms.Address) {
	if m, ok := a.Param[0x0426]; ok && len(m) == 1 {
		p.MMS = m[0] == 1
	}
	// p.LP bool
	p.SRQ = false
	p.TMR = mr
	p.RA = a.Src.Clone()
	p.SCTS = scts
	p.DT = dt
	p.ST = 0x01
	if state, ok := a.Param[0x0427]; ok && len(state) == 1 {
		p.ST = stAtoP(state[0])
	} else if status, ok := receiptTextStatus(a.ShortMessage.Text); ok {
		p.ST = status
	}
	if a.ShortMessage.Text != "" || len(a.ShortMessage.UDH) != 0 {
		p.PID = &a.ProtocolId
		p.DCS = dcsAtoP(a.DataCoding)
		p.UD = udAtoP(a.ShortMessage)
	}
	da = a.Dst.Clone()
	return
}

func ReportPtoA(p sms.StatusReport, da sms.Address) (a DeliverSM) {
	// a.SvcType string
	a.Src = p.RA.Clone()
	a.Dst = da.Clone()
	a.EsmClass.Type = DeliveryReceipt
	// a.ProtocolId
	// a.PriorityFlag
	// a.ScheduleDeliveryTime
	// a.ValidityPeriod string
	// a.RegisteredDelivery registeredDelivery
	// a.ReplaceIfPresentFlag bool
	a.DataCoding = dcsPtoA(p.DCS)
	// a.SmDefaultMsgId byte
	a.ShortMessage = udPtoA(p.UD)
	a.Param = OptionalParameters{
		0x0427: {stPtoA(p.ST)},
	}

	return
}

func DeliverReportAtoP(c StatusCode) (p sms.DeliverReport) {
	p.FCS, p.CS = statustoFCS(c)
	return
}

func SubmitReportAtoP(c StatusCode, scts time.Time) (p sms.SubmitReport) {
	p.SCTS = scts
	p.FCS, p.CS = statustoFCS(c)
	return
}

func statustoFCS(c StatusCode) (byte, byte) {
	switch c {
	case StatOK:
		return 0x00, 0x00
	case StatInvSubRep, StatReplaceFail:
		return 0x82, 0x15 // Cannot replace short message; short message transfer rejected.
	case StatSysErr:
		return 0xC2, 0x7F // SC system failure; interworking, unspecified.
	case StatInvDstAdr, StatInvDstTON, StatInvDstNPI:
		return 0xC3, 0x01 // Invalid SME address; unassigned number.
	case StatMsgQFul:
		return 0xD3, 0x16 // Memory capacity exceeded.
	case StatThrottled:
		return 0xC0, 0x2A // SC busy; congestion.
	default:
		return 0xFF, 0x7F // Unspecified TP-FCS cause; interworking, unspecified.
	}
}

func DeliverReportPtoA(p sms.DeliverReport) StatusCode {
	return fcstoStatus(p.FCS, p.CS, false)
}

func SubmitReportPtoA(p sms.SubmitReport) StatusCode {
	return fcstoStatus(p.FCS, p.CS, true)
}

func fcstoStatus(fcs, cs byte, submit bool) StatusCode {
	// Prefer a recognized TP-FCS cause; use RP-CS when TP-FCS is unknown.
	switch fcs {
	case 0x00:
		return StatOK
	case 0x82:
		if submit {
			return StatInvSubRep
		}
	case 0xC2:
		return StatSysErr
	case 0xC3:
		return StatInvDstAdr
	case 0xC0:
		return StatThrottled
	case 0xD3:
		return StatMsgQFul
	}
	switch cs {
	case 0x01, 0x1B, 0x1C, 0x1E:
		return StatInvDstAdr
	case 0x16:
		return StatMsgQFul
	case 0x2A:
		return StatThrottled
	}
	// StatDeliveryFailure is reserved for data_sm_resp, so use a status valid for this response PDU.
	if submit {
		return StatSubmitFail
	}
	return StatSysErr
}
