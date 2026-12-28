package physio

import (
	"fmt"
	"net/url"
	"sort"
	"strings"
)

// ---------- therapist utilisation ----------

// UtilRow is one therapist over a period.
type UtilRow struct {
	TherapistID  int    `json:"therapistId"`
	Name         string `json:"name"`
	Sessions     int    `json:"sessions"`
	Patients     int    `json:"patients"`
	Incomplete   int    `json:"incomplete"` // visits whose SOAP note has an empty section
	Capacity     string `json:"capacity"`   // slots available in the period, one decimal
	Utilisation  string `json:"utilisation"`
	DaysNoSlots  int    `json:"daysNoSlots"` // days in the period before any capacity was recorded
	CapacityNote string `json:"capacityNote"`
}

type Utilisation struct {
	From  string    `json:"from"`
	To    string    `json:"to"`
	Days  int       `json:"days"`
	Rows  []UtilRow `json:"rows"`
	Total UtilRow   `json:"total"`
}

// Utilisation counts the live visits each therapist gave from from to to
// inclusive, against the sessions they had available. Capacity is summed day
// by day from the slots-per-week in force on each day, so a change of
// capacity applies only from its own date. Percentages are worked in integers
// and rounded half up to one decimal.
func (l *Log) Utilisation(from, to string) (Utilisation, error) {
	if _, err := ParseDate(from); err != nil {
		return Utilisation{}, err
	}
	if _, err := ParseDate(to); err != nil {
		return Utilisation{}, err
	}
	if to < from {
		return Utilisation{}, fmt.Errorf("the period ends on %s, before it starts on %s", to, from)
	}
	days := daysBetween(from, to) + 1
	if days > 3660 {
		return Utilisation{}, fmt.Errorf("choose a period of at most ten years")
	}
	ix := l.index()
	u := Utilisation{From: from, To: to, Days: days, Rows: []UtilRow{}}
	ids := []int{}
	for id := range ix.therapists {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	var totalSevenths int64
	allPatients := map[int]bool{}
	for _, id := range ids {
		t, _ := ix.therapist(id)
		r := UtilRow{TherapistID: id, Name: t.Name}
		patients := map[int]bool{}
		for _, e := range l.Entries {
			if e.Kind != KindVisit || e.Visit.TherapistID != id || !ix.live(e.ID) || e.Visit.Date < from || e.Visit.Date > to {
				continue
			}
			r.Sessions++
			patients[e.Visit.PatientID] = true
			allPatients[e.Visit.PatientID] = true
			if note, _ := ix.effectiveNote(e.ID); len(note.Missing()) > 0 {
				r.Incomplete++
			}
		}
		r.Patients = len(patients)
		var sevenths int64 // capacity × 7, so a week of 30 slots spread over days stays exact
		for d := from; d <= to; d = addDays(d, 1) {
			slots, ok := ix.slotsOn(id, d)
			if !ok {
				r.DaysNoSlots++
			}
			sevenths += int64(slots)
		}
		totalSevenths += sevenths
		r.Capacity, r.Utilisation, r.CapacityNote = utilText(r.Sessions, sevenths, r.DaysNoSlots)
		u.Total.Sessions += r.Sessions
		u.Total.Incomplete += r.Incomplete
		u.Total.DaysNoSlots += r.DaysNoSlots
		u.Rows = append(u.Rows, r)
	}
	u.Total.Name = "All therapists"
	u.Total.Patients = len(allPatients)
	u.Total.Capacity, u.Total.Utilisation, u.Total.CapacityNote = utilText(u.Total.Sessions, totalSevenths, u.Total.DaysNoSlots)
	return u, nil
}

func utilText(sessions int, sevenths int64, daysNoSlots int) (capacity, pct, note string) {
	// capacity in tenths of a slot, rounded half up
	capTenths := (sevenths*10*2 + 7) / 14
	capacity = formatTenths(capTenths)
	if sevenths == 0 {
		return capacity, "", "No sessions-per-week recorded for this period, so no percentage can be worked out."
	}
	permille := (int64(sessions)*7*1000*2 + sevenths) / (2 * sevenths) // sessions ÷ (sevenths/7), in tenths of a per cent
	pct = formatTenths(permille) + "%"
	if daysNoSlots > 0 {
		note = fmt.Sprintf("%d day(s) of the period fall before any capacity was recorded and count as zero slots.", daysNoSlots)
	}
	return capacity, pct, note
}

// ---------- home-exercise plan messages ----------

// PlanMessage is the text of a plan as it would be sent, written in the
// tool's own plain layout.
func PlanMessage(clinic, patient, therapist string, h HEP) string {
	var b strings.Builder
	head := "Your home exercises"
	if clinic != "" {
		head += " from " + clinic
	}
	fmt.Fprintf(&b, "%s\n", head)
	if patient != "" {
		fmt.Fprintf(&b, "For %s · %s · %s\n", firstName(patient), h.Date, therapist)
	}
	for i, x := range h.Exercises {
		parts := []string{}
		if x.Sets > 0 {
			parts = append(parts, fmt.Sprintf("%d sets", x.Sets))
		}
		if x.Reps > 0 {
			parts = append(parts, fmt.Sprintf("%d reps", x.Reps))
		}
		if x.HoldSec > 0 {
			parts = append(parts, fmt.Sprintf("hold %d s", x.HoldSec))
		}
		if x.PerDay > 0 {
			parts = append(parts, fmt.Sprintf("%d× a day", x.PerDay))
		}
		line := fmt.Sprintf("%d. %s", i+1, x.Name)
		if len(parts) > 0 {
			line += " — " + strings.Join(parts, ", ")
		}
		if x.Notes != "" {
			line += ". " + x.Notes
		}
		b.WriteString(line + "\n")
	}
	if h.Advice != "" {
		b.WriteString(h.Advice + "\n")
	}
	b.WriteString("Stop and call us if an exercise causes sharp or increasing pain.")
	return b.String()
}

// firstName keeps a full name out of a message that might be forwarded.
func firstName(name string) string {
	f := strings.Fields(name)
	if len(f) == 0 {
		return ""
	}
	return f[0]
}

// WhatsAppLink is a wa.me click-to-chat link with the message filled in, or
// "" with no phone. Opening it sends nothing: the user still presses send in
// their own WhatsApp.
func WhatsAppLink(phone, message string) string {
	if phone == "" {
		return ""
	}
	return "https://wa.me/" + phone + "?text=" + strings.ReplaceAll(url.QueryEscape(message), "+", "%20")
}

// ---------- the patient record ----------

type PatientVersion struct {
	EntryID    int     `json:"entryId"`
	RecordedAt string  `json:"recordedAt"`
	Patient    Patient `json:"patient"`
}

type AddendumView struct {
	ID         int    `json:"id"`
	RecordedAt string `json:"recordedAt"`
	Reason     string `json:"reason"`
	Note       SOAP   `json:"note"`
	Voided     bool   `json:"voided"`
}

type VisitView struct {
	ID          int            `json:"id"`
	Date        string         `json:"date"`
	RecordedAt  string         `json:"recordedAt"`
	Therapist   string         `json:"therapist"`
	TherapistID int            `json:"therapistId"`
	PayAs       string         `json:"payAs"`
	Amount      string         `json:"amount"`
	PackageID   int            `json:"packageId"` // 0 for a package visit no package covered
	Package     string         `json:"package"`
	Note        SOAP           `json:"note"`
	Original    SOAP           `json:"original"`
	Amended     bool           `json:"amended"`
	Missing     []string       `json:"missing"`
	Addenda     []AddendumView `json:"addenda"`
	Voided      bool           `json:"voided"`
	VoidReason  string         `json:"voidReason,omitempty"`
}

type AssessmentView struct {
	ID         int       `json:"id"`
	Date       string    `json:"date"`
	RecordedAt string    `json:"recordedAt"`
	Therapist  string    `json:"therapist"`
	Measures   []Measure `json:"measures"`
	Voided     bool      `json:"voided"`
	VoidReason string    `json:"voidReason,omitempty"`
}

type SentView struct {
	ID         int    `json:"id"`
	Channel    string `json:"channel"`
	SentOn     string `json:"sentOn"`
	RecordedAt string `json:"recordedAt"`
	Voided     bool   `json:"voided"`
}

type HEPView struct {
	ID         int        `json:"id"`
	Date       string     `json:"date"`
	Therapist  string     `json:"therapist"`
	Exercises  []Exercise `json:"exercises"`
	Advice     string     `json:"advice"`
	Current    bool       `json:"current"`
	Status     string     `json:"status"` // prepared, marked-sent, superseded, voided
	Message    string     `json:"message"`
	WhatsApp   string     `json:"whatsapp"`
	Sent       []SentView `json:"sent"`
	Voided     bool       `json:"voided"`
	VoidReason string     `json:"voidReason,omitempty"`
}

type Record struct {
	ID          int              `json:"id"`
	Patient     Patient          `json:"patient"`
	Versions    []PatientVersion `json:"versions"`
	Wallet      Wallet           `json:"wallet"`
	Visits      []VisitView      `json:"visits"`
	Assessments []AssessmentView `json:"assessments"`
	Progress    []Trend          `json:"progress"`
	Plans       []HEPView        `json:"plans"`
	LastPlan    string           `json:"lastPlan"` // the Plan section of the latest live visit, for reference only
}

// PatientRecord gathers one patient's whole record, newest first, voided
// entries included and marked.
func (l *Log) PatientRecord(id int, asOf string) (Record, error) {
	ix := l.index()
	p, ok := ix.patient(id)
	if !ok {
		return Record{}, fmt.Errorf("there is no patient #%d", id)
	}
	r := Record{ID: id, Patient: p, Visits: []VisitView{}, Assessments: []AssessmentView{}, Plans: []HEPView{}}
	for _, eid := range ix.patients[id] {
		e := ix.byID[eid]
		r.Versions = append(r.Versions, PatientVersion{EntryID: eid, RecordedAt: e.RecordedAt, Patient: *e.Patient})
	}
	r.Wallet = ix.wallet(id, asOf)
	assigned, _ := ix.allocate(id, "9999-12-31")
	tname := func(tid int) string { t, _ := ix.therapist(tid); return t.Name }
	voidReason := func(eid int) (bool, string) {
		if by, gone := ix.voidedBy[eid]; gone {
			return true, ix.byID[by].Void.Reason
		}
		return false, ""
	}
	currentPlan, lastPlanDate := 0, ""
	lastVisitDate := ""
	for _, e := range l.Entries {
		switch {
		case e.Kind == KindVisit && e.Visit.PatientID == id:
			v := e.Visit
			vv := VisitView{ID: e.ID, Date: v.Date, RecordedAt: e.RecordedAt, Therapist: tname(v.TherapistID), TherapistID: v.TherapistID,
				PayAs: v.PayAs, Original: v.Note, Addenda: []AddendumView{}}
			if v.PayAs == PaySeparate {
				vv.Amount = FormatMoney(v.AmountMinor, v.Currency)
			}
			vv.Voided, vv.VoidReason = voidReason(e.ID)
			if v.PayAs == PayPackage && !vv.Voided {
				vv.PackageID = assigned[e.ID]
				if vv.PackageID != 0 {
					vv.Package = ix.byID[vv.PackageID].Package.Name
				}
			}
			var amendedBy int
			vv.Note, amendedBy = ix.effectiveNote(e.ID)
			vv.Amended = amendedBy != 0
			vv.Missing = vv.Note.Missing()
			for _, aid := range ix.addenda[e.ID] {
				a := ix.byID[aid]
				dead, _ := voidReason(aid)
				vv.Addenda = append(vv.Addenda, AddendumView{ID: aid, RecordedAt: a.RecordedAt, Reason: a.Addendum.Reason, Note: a.Addendum.Note, Voided: dead})
			}
			if !vv.Voided && v.Date >= lastVisitDate {
				lastVisitDate, r.LastPlan = v.Date, vv.Note.P
			}
			r.Visits = append(r.Visits, vv)
		case e.Kind == KindAssessment && e.Assessment.PatientID == id:
			av := AssessmentView{ID: e.ID, Date: e.Assessment.Date, RecordedAt: e.RecordedAt, Therapist: tname(e.Assessment.TherapistID), Measures: e.Assessment.Measures}
			av.Voided, av.VoidReason = voidReason(e.ID)
			r.Assessments = append(r.Assessments, av)
		case e.Kind == KindHEP && e.HEP.PatientID == id:
			if ix.live(e.ID) && e.HEP.Date >= lastPlanDate {
				currentPlan, lastPlanDate = e.ID, e.HEP.Date
			}
		}
	}
	for _, e := range l.Entries {
		if e.Kind != KindHEP || e.HEP.PatientID != id {
			continue
		}
		h := e.HEP
		hv := HEPView{ID: e.ID, Date: h.Date, Therapist: tname(h.TherapistID), Exercises: h.Exercises, Advice: h.Advice, Sent: []SentView{}}
		hv.Voided, hv.VoidReason = voidReason(e.ID)
		hv.Current = e.ID == currentPlan
		hv.Message = PlanMessage(l.Settings.Clinic, p.Name, hv.Therapist, *h)
		hv.WhatsApp = WhatsAppLink(p.Phone, hv.Message)
		liveSent := 0
		for _, sid := range ix.hepSent[e.ID] {
			s := ix.byID[sid]
			dead, _ := voidReason(sid)
			if !dead {
				liveSent++
			}
			hv.Sent = append(hv.Sent, SentView{ID: sid, Channel: s.HEPSent.Channel, SentOn: s.HEPSent.SentOn, RecordedAt: s.RecordedAt, Voided: dead})
		}
		switch {
		case hv.Voided:
			hv.Status = "voided"
		case !hv.Current:
			hv.Status = "superseded"
		case liveSent > 0:
			hv.Status = "marked-sent"
		default:
			hv.Status = "prepared"
		}
		r.Plans = append(r.Plans, hv)
	}
	r.Progress = l.Progress(id)
	sort.SliceStable(r.Visits, func(i, j int) bool {
		if r.Visits[i].Date != r.Visits[j].Date {
			return r.Visits[i].Date > r.Visits[j].Date
		}
		return r.Visits[i].ID > r.Visits[j].ID
	})
	sort.SliceStable(r.Assessments, func(i, j int) bool { return r.Assessments[i].Date > r.Assessments[j].Date })
	sort.SliceStable(r.Plans, func(i, j int) bool { return r.Plans[i].ID > r.Plans[j].ID })
	return r, nil
}

// ---------- lists for the forms ----------

type PatientSummary struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	FileNo    string `json:"fileNo"`
	Phone     string `json:"phone"`
	Condition string `json:"condition"`
	Usable    int    `json:"usable"`
	LastVisit string `json:"lastVisit"`
}

type TherapistSummary struct {
	ID           int    `json:"id"`
	Name         string `json:"name"`
	SlotsPerWeek int    `json:"slotsPerWeek"`
	From         string `json:"from"`
}

func (l *Log) Patients(asOf string) []PatientSummary {
	ix := l.index()
	last := map[int]string{}
	for _, e := range l.Entries {
		if e.Kind == KindVisit && ix.live(e.ID) && e.Visit.Date > last[e.Visit.PatientID] {
			last[e.Visit.PatientID] = e.Visit.Date
		}
	}
	out := []PatientSummary{}
	for id := range ix.patients {
		p, _ := ix.patient(id)
		out = append(out, PatientSummary{ID: id, Name: p.Name, FileNo: p.FileNo, Phone: p.Phone, Condition: p.Condition, Usable: ix.wallet(id, asOf).Usable, LastVisit: last[id]})
	}
	sort.Slice(out, func(i, j int) bool {
		if Fold(out[i].Name) != Fold(out[j].Name) {
			return Fold(out[i].Name) < Fold(out[j].Name)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (l *Log) Therapists() []TherapistSummary {
	ix := l.index()
	out := []TherapistSummary{}
	for id := range ix.therapists {
		t, _ := ix.therapist(id)
		out = append(out, TherapistSummary{ID: id, Name: t.Name, SlotsPerWeek: t.SlotsPerWeek, From: t.From})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
