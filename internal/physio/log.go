// Package physio is the clinic's record: patients, therapists, packages sold,
// visits with their SOAP notes, assessments, home-exercise plans, and the
// corrections made to any of them.
//
// Everything is one append-only log. Nothing is edited and nothing is deleted:
// a mistake is put right by a new entry that voids or amends the old one, and
// both stay visible. Every number the clinic sees — sessions left, visits not
// covered by a package, a change in pain since the first visit, a therapist's
// utilisation — is worked out by replaying the log, so there is no stored
// running total that can drift from the entries behind it.
package physio

import (
	"fmt"
	"strings"
	"time"
)

// Format tags the data file layout so a later version can tell an old file
// from a damaged one.
const Format = "physio-log-v1"

type Kind string

const (
	KindTherapist  Kind = "therapist"
	KindPatient    Kind = "patient"
	KindPackage    Kind = "package"
	KindVisit      Kind = "visit"
	KindAssessment Kind = "assessment"
	KindHEP        Kind = "hep"
	KindHEPSent    Kind = "hep-sent"
	KindVoid       Kind = "void"
	KindAddendum   Kind = "addendum"
)

// Log is the whole data file.
type Log struct {
	Format   string   `json:"format"`
	Settings Settings `json:"settings"`
	Entries  []Entry  `json:"entries"`
}

// Settings are the clinic's own conventions. None of them is a rule from any
// authority. Thresholds only change what is flagged today; they rewrite no
// past entry. The currency is copied into each package and visit as it is
// recorded, so changing it later does not re-denominate old sales.
type Settings struct {
	Clinic         string `json:"clinic"`
	Currency       string `json:"currency"`
	LowSessions    int    `json:"lowSessions"`
	ExpiryWarnDays int    `json:"expiryWarnDays"`
}

func DefaultSettings() Settings {
	return Settings{Currency: "INR", LowSessions: 2, ExpiryWarnDays: 14}
}

func (s Settings) Validate() error {
	if !currencies[s.Currency] {
		return fmt.Errorf("currency %q: use INR or PHP", s.Currency)
	}
	if s.LowSessions < 0 || s.LowSessions > 100 {
		return fmt.Errorf("the low-sessions warning must be 0 to 100 sessions")
	}
	if s.ExpiryWarnDays < 0 || s.ExpiryWarnDays > 365 {
		return fmt.Errorf("the expiry warning must be 0 to 365 days")
	}
	if len(s.Clinic) > 200 {
		return fmt.Errorf("the clinic name is too long")
	}
	return nil
}

func New() *Log { return &Log{Format: Format, Settings: DefaultSettings(), Entries: []Entry{}} }

// Entry is one line of the log. ID and RecordedAt are set by Append from the
// position in the log and the clock; whatever the caller sends for them is
// ignored. Every other date is what the user asserts happened.
type Entry struct {
	ID         int    `json:"id"`
	Kind       Kind   `json:"kind"`
	RecordedAt string `json:"recordedAt"`

	Therapist  *Therapist  `json:"therapist,omitempty"`
	Patient    *Patient    `json:"patient,omitempty"`
	Package    *Package    `json:"package,omitempty"`
	Visit      *Visit      `json:"visit,omitempty"`
	Assessment *Assessment `json:"assessment,omitempty"`
	HEP        *HEP        `json:"hep,omitempty"`
	HEPSent    *HEPSent    `json:"hepSent,omitempty"`
	Void       *Void       `json:"void,omitempty"`
	Addendum   *Addendum   `json:"addendum,omitempty"`
}

// Therapist is one version of a therapist's details. Of is 0 for a new
// therapist (who is then known by this entry's ID) or the ID of the therapist
// being updated. SlotsPerWeek applies from From onwards, so a change of
// capacity does not rewrite last month's utilisation.
type Therapist struct {
	Of           int    `json:"of"`
	Name         string `json:"name"`
	SlotsPerWeek int    `json:"slotsPerWeek"`
	From         string `json:"from"`
	DuplicateOK  bool   `json:"duplicateOk,omitempty"`
}

// Patient is one version of a patient's details; Of works as for Therapist.
// Phone is digits only, country code first, as wa.me needs it.
type Patient struct {
	Of          int    `json:"of"`
	Name        string `json:"name"`
	FileNo      string `json:"fileNo"`
	Phone       string `json:"phone"`
	Condition   string `json:"condition"`
	DuplicateOK bool   `json:"duplicateOk,omitempty"`
}

// Package is a block of sessions sold to one patient. A visit can draw on it
// from StartsOn to ValidUntil inclusive; an empty ValidUntil never lapses.
type Package struct {
	PatientID  int    `json:"patientId"`
	Name       string `json:"name"`
	Sessions   int    `json:"sessions"`
	PriceMinor int64  `json:"priceMinor"`
	Currency   string `json:"currency"`
	StartsOn   string `json:"startsOn"`
	ValidUntil string `json:"validUntil"`
}

// How a visit is paid for.
const (
	PayPackage  = "package"
	PaySeparate = "separate"
	PayNoCharge = "no-charge"
)

// Visit is one attended session and its SOAP note.
type Visit struct {
	PatientID     int    `json:"patientId"`
	TherapistID   int    `json:"therapistId"`
	Date          string `json:"date"`
	PayAs         string `json:"payAs"`
	AmountMinor   int64  `json:"amountMinor"`
	Currency      string `json:"currency"`
	SecondSameDay bool   `json:"secondSameDay,omitempty"`
	Note          SOAP   `json:"note"`
}

// SOAP is the four sections of a visit note.
type SOAP struct {
	S string `json:"s"`
	O string `json:"o"`
	A string `json:"a"`
	P string `json:"p"`
}

// Missing names the sections left empty.
func (n SOAP) Missing() []string {
	out := []string{}
	for _, part := range []struct{ name, text string }{
		{"Subjective", n.S}, {"Objective", n.O}, {"Assessment", n.A}, {"Plan", n.P},
	} {
		if strings.TrimSpace(part.text) == "" {
			out = append(out, part.name)
		}
	}
	return out
}

type Assessment struct {
	PatientID   int       `json:"patientId"`
	TherapistID int       `json:"therapistId"`
	Date        string    `json:"date"`
	Measures    []Measure `json:"measures"`
}

type HEP struct {
	PatientID   int        `json:"patientId"`
	TherapistID int        `json:"therapistId"`
	Date        string     `json:"date"`
	Exercises   []Exercise `json:"exercises"`
	Advice      string     `json:"advice"`
}

type Exercise struct {
	Name    string `json:"name"`
	Sets    int    `json:"sets"`
	Reps    int    `json:"reps"`
	HoldSec int    `json:"holdSec"`
	PerDay  int    `json:"perDay"`
	Notes   string `json:"notes"`
}

// HEPSent is the user's own statement that they sent a plan. The tool cannot
// send anything and cannot see whether a message arrived.
type HEPSent struct {
	HEPID   int    `json:"hepId"`
	Channel string `json:"channel"`
	SentOn  string `json:"sentOn"`
}

var sendChannels = map[string]bool{"whatsapp": true, "sms": true, "printed": true, "in-person": true, "other": true}

// Void cancels an earlier entry. The entry stays in the log, marked.
type Void struct {
	Target int    `json:"target"`
	Reason string `json:"reason"`
}

// Addendum replaces the SOAP note of a visit, with a reason. The original
// note and every earlier addendum stay in the record.
type Addendum struct {
	Target int    `json:"target"`
	Note   SOAP   `json:"note"`
	Reason string `json:"reason"`
}

var voidable = map[Kind]bool{KindPackage: true, KindVisit: true, KindAssessment: true, KindHEP: true, KindHEPSent: true, KindAddendum: true}

const maxText = 8000

// Append validates an entry against the log as it stands and the clock, adds
// it, and returns it as stored. On error the log is unchanged.
func (l *Log) Append(in Entry, now time.Time) (Entry, error) {
	ix := l.index()
	today := Today(now)
	e := Entry{ID: len(l.Entries) + 1, Kind: in.Kind, RecordedAt: now.UTC().Format(time.RFC3339)}
	var err error
	switch in.Kind {
	case KindTherapist:
		e.Therapist, err = ix.checkTherapist(in.Therapist)
	case KindPatient:
		e.Patient, err = ix.checkPatient(in.Patient)
	case KindPackage:
		e.Package, err = ix.checkPackage(in.Package, l.Settings.Currency)
	case KindVisit:
		e.Visit, err = ix.checkVisit(in.Visit, today, l.Settings.Currency)
	case KindAssessment:
		e.Assessment, err = ix.checkAssessment(in.Assessment, today)
	case KindHEP:
		e.HEP, err = ix.checkHEP(in.HEP, today)
	case KindHEPSent:
		e.HEPSent, err = ix.checkHEPSent(in.HEPSent, today)
	case KindVoid:
		e.Void, err = ix.checkVoid(in.Void)
	case KindAddendum:
		e.Addendum, err = ix.checkAddendum(in.Addendum)
	default:
		err = fmt.Errorf("%q is not a kind of entry this tool records", in.Kind)
	}
	if err != nil {
		return Entry{}, err
	}
	l.Entries = append(l.Entries, e)
	return e, nil
}

// Check refuses a log that cannot be the one this tool wrote: entries out of
// sequence, an unknown kind, a reference to an entry that does not exist yet.
// It replays every entry through the same rules Append used, except the clock.
func (l *Log) Check() error {
	if l.Format != Format {
		return fmt.Errorf("the data file says format %q, this tool reads %q", l.Format, Format)
	}
	if err := l.Settings.Validate(); err != nil {
		return err
	}
	replay := &Log{Format: Format, Settings: l.Settings}
	for i, e := range l.Entries {
		if e.ID != i+1 {
			return fmt.Errorf("entry %d is numbered %d: entries are missing or out of order", i+1, e.ID)
		}
		// Replay under the entry's own recording time, so "not in the future" means what it meant then.
		at, err := time.Parse(time.RFC3339, e.RecordedAt)
		if err != nil {
			return fmt.Errorf("entry %d has no readable recording time", e.ID)
		}
		replay.Settings.Currency = currencyOf(e, l.Settings.Currency)
		got, err := replay.Append(e, at.Add(14*time.Hour)) // the latest zone on earth; the day was the recorder's own
		if err != nil {
			return fmt.Errorf("entry %d does not hold up: %w", e.ID, err)
		}
		got.RecordedAt = e.RecordedAt
		replay.Entries[len(replay.Entries)-1] = got
	}
	return nil
}

func currencyOf(e Entry, fallback string) string {
	if e.Package != nil && e.Package.Currency != "" {
		return e.Package.Currency
	}
	if e.Visit != nil && e.Visit.Currency != "" {
		return e.Visit.Currency
	}
	return fallback
}

// ---------- the index every view is read through ----------

type index struct {
	log        *Log
	byID       map[int]*Entry
	voidedBy   map[int]int   // entry id -> id of the void that cancelled it
	addenda    map[int][]int // visit id -> addendum ids in order
	patients   map[int][]int // patient id -> version entry ids in order
	therapists map[int][]int // therapist id -> version entry ids in order
	hepSent    map[int][]int // hep id -> hep-sent ids
}

func (l *Log) index() *index {
	ix := &index{log: l, byID: map[int]*Entry{}, voidedBy: map[int]int{}, addenda: map[int][]int{},
		patients: map[int][]int{}, therapists: map[int][]int{}, hepSent: map[int][]int{}}
	for i := range l.Entries {
		e := &l.Entries[i]
		ix.byID[e.ID] = e
		switch e.Kind {
		case KindVoid:
			ix.voidedBy[e.Void.Target] = e.ID
		case KindAddendum:
			ix.addenda[e.Addendum.Target] = append(ix.addenda[e.Addendum.Target], e.ID)
		case KindPatient:
			id := e.Patient.Of
			if id == 0 {
				id = e.ID
			}
			ix.patients[id] = append(ix.patients[id], e.ID)
		case KindTherapist:
			id := e.Therapist.Of
			if id == 0 {
				id = e.ID
			}
			ix.therapists[id] = append(ix.therapists[id], e.ID)
		case KindHEPSent:
			ix.hepSent[e.HEPSent.HEPID] = append(ix.hepSent[e.HEPSent.HEPID], e.ID)
		}
	}
	return ix
}

func (ix *index) live(id int) bool { _, gone := ix.voidedBy[id]; return !gone }

func (ix *index) patient(id int) (Patient, bool) {
	v := ix.patients[id]
	if len(v) == 0 {
		return Patient{}, false
	}
	return *ix.byID[v[len(v)-1]].Patient, true
}

func (ix *index) therapist(id int) (Therapist, bool) {
	v := ix.therapists[id]
	if len(v) == 0 {
		return Therapist{}, false
	}
	return *ix.byID[v[len(v)-1]].Therapist, true
}

// slotsOn is the capacity in force for a therapist on a day: the version
// with the latest From on or before it, the later entry winning a tie.
func (ix *index) slotsOn(id int, day string) (int, bool) {
	best, found, bestFrom := 0, false, ""
	for _, eid := range ix.therapists[id] {
		t := ix.byID[eid].Therapist
		if t.From <= day && t.From >= bestFrom {
			best, found, bestFrom = t.SlotsPerWeek, true, t.From
		}
	}
	return best, found
}

// effectiveNote is a visit's note after its latest live addendum.
func (ix *index) effectiveNote(visitID int) (SOAP, int) {
	note := ix.byID[visitID].Visit.Note
	amended := 0
	for _, aid := range ix.addenda[visitID] {
		if ix.live(aid) {
			note, amended = ix.byID[aid].Addendum.Note, aid
		}
	}
	return note, amended
}

// ---------- validation, one kind at a time ----------

func need(s, what string, max int) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", fmt.Errorf("%s is needed", what)
	}
	if len(s) > max {
		return "", fmt.Errorf("%s is too long", what)
	}
	return s, nil
}

func optional(s, what string, max int) (string, error) {
	s = strings.TrimSpace(s)
	if len(s) > max {
		return "", fmt.Errorf("%s is too long", what)
	}
	return s, nil
}

func (ix *index) checkTherapist(in *Therapist) (*Therapist, error) {
	if in == nil {
		return nil, fmt.Errorf("therapist details are missing")
	}
	t := *in
	var err error
	if t.Name, err = need(t.Name, "the therapist's name", 120); err != nil {
		return nil, err
	}
	if t.SlotsPerWeek < 0 || t.SlotsPerWeek > 200 {
		return nil, fmt.Errorf("sessions available a week must be 0 to 200")
	}
	if t.From, err = ParseDate(t.From); err != nil {
		return nil, fmt.Errorf("the date the capacity applies from: %w", err)
	}
	if t.Of != 0 {
		if _, ok := ix.therapist(t.Of); !ok {
			return nil, fmt.Errorf("there is no therapist #%d to update", t.Of)
		}
	}
	if !t.DuplicateOK {
		for id := range ix.therapists {
			other, _ := ix.therapist(id)
			if id != t.Of && Fold(other.Name) == Fold(t.Name) {
				return nil, fmt.Errorf("a therapist called %q is already on the list as #%d; tick \"this is a different person\" only if it is", other.Name, id)
			}
		}
	}
	return &t, nil
}

// NormalisePhone keeps the digits of a phone number and insists on a country
// code, because a wa.me link to a number without one opens a chat with
// somebody else or with nobody.
func NormalisePhone(raw string) (string, error) {
	var b strings.Builder
	for _, r := range raw {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '(' || r == ')' || r == '+' || r == '.':
		default:
			return "", fmt.Errorf("%q is not a phone number", raw)
		}
	}
	d := b.String()
	if d == "" {
		return "", nil
	}
	if strings.HasPrefix(d, "0") {
		return "", fmt.Errorf("phone %q: start with the country code (91 for India, 63 for the Philippines), not 0", raw)
	}
	if len(d) < 11 || len(d) > 15 {
		return "", fmt.Errorf("phone %q: give the full number with its country code, for example 91 98450 12345 or 63 917 123 4567", raw)
	}
	return d, nil
}

func (ix *index) checkPatient(in *Patient) (*Patient, error) {
	if in == nil {
		return nil, fmt.Errorf("patient details are missing")
	}
	p := *in
	var err error
	if p.Name, err = need(p.Name, "the patient's name", 120); err != nil {
		return nil, err
	}
	if p.FileNo, err = optional(p.FileNo, "the file number", 40); err != nil {
		return nil, err
	}
	if p.Condition, err = optional(p.Condition, "the condition", 300); err != nil {
		return nil, err
	}
	if p.Phone, err = NormalisePhone(p.Phone); err != nil {
		return nil, err
	}
	if p.Of != 0 {
		if _, ok := ix.patient(p.Of); !ok {
			return nil, fmt.Errorf("there is no patient #%d to update", p.Of)
		}
	}
	if !p.DuplicateOK {
		for id := range ix.patients {
			if id == p.Of {
				continue
			}
			other, _ := ix.patient(id)
			same := Fold(other.Name) == Fold(p.Name)
			if p.Phone != "" && other.Phone == p.Phone {
				same = true
			}
			if p.FileNo != "" && Fold(other.FileNo) == Fold(p.FileNo) {
				same = true
			}
			if same {
				return nil, fmt.Errorf("this looks like patient #%d, %s (same name, phone or file number); open that record, or tick \"this is a different patient\" if it really is", id, other.Name)
			}
		}
	}
	return &p, nil
}

func (ix *index) needPatient(id int) error {
	if _, ok := ix.patient(id); !ok {
		return fmt.Errorf("choose a patient: #%d is not on the list", id)
	}
	return nil
}

func (ix *index) needTherapist(id int) error {
	if _, ok := ix.therapist(id); !ok {
		return fmt.Errorf("choose a therapist: #%d is not on the list", id)
	}
	return nil
}

func pastDay(raw, what, today string) (string, error) {
	d, err := ParseDate(raw)
	if err != nil {
		return "", fmt.Errorf("%s: %w", what, err)
	}
	if d > today {
		return "", fmt.Errorf("%s %s is after today (%s): record what has happened, not what is booked", what, d, today)
	}
	return d, nil
}

func (ix *index) checkPackage(in *Package, currency string) (*Package, error) {
	if in == nil {
		return nil, fmt.Errorf("package details are missing")
	}
	p := *in
	var err error
	if err = ix.needPatient(p.PatientID); err != nil {
		return nil, err
	}
	if p.Name, err = need(p.Name, "the package name", 120); err != nil {
		return nil, err
	}
	if p.Sessions < 1 || p.Sessions > 500 {
		return nil, fmt.Errorf("a package holds 1 to 500 sessions")
	}
	if p.PriceMinor < 0 || p.PriceMinor > 1e14 {
		return nil, fmt.Errorf("the price is not an amount this tool accepts")
	}
	if p.StartsOn, err = ParseDate(p.StartsOn); err != nil {
		return nil, fmt.Errorf("the first day it can be used: %w", err)
	}
	if strings.TrimSpace(p.ValidUntil) != "" {
		if p.ValidUntil, err = ParseDate(p.ValidUntil); err != nil {
			return nil, fmt.Errorf("valid until: %w", err)
		}
		if p.ValidUntil < p.StartsOn {
			return nil, fmt.Errorf("the package ends on %s, before it starts on %s", p.ValidUntil, p.StartsOn)
		}
	} else {
		p.ValidUntil = ""
	}
	p.Currency = currency
	return &p, nil
}

func (ix *index) checkVisit(in *Visit, today, currency string) (*Visit, error) {
	if in == nil {
		return nil, fmt.Errorf("visit details are missing")
	}
	v := *in
	var err error
	if err = ix.needPatient(v.PatientID); err != nil {
		return nil, err
	}
	if err = ix.needTherapist(v.TherapistID); err != nil {
		return nil, err
	}
	if v.Date, err = pastDay(v.Date, "the visit date", today); err != nil {
		return nil, err
	}
	switch v.PayAs {
	case PayPackage, PayNoCharge:
		v.AmountMinor = 0
	case PaySeparate:
		if v.AmountMinor <= 0 || v.AmountMinor > 1e14 {
			return nil, fmt.Errorf("a visit paid for separately needs the amount paid")
		}
	default:
		return nil, fmt.Errorf("say how the visit is paid for: from a package, paid separately, or no charge")
	}
	if err = checkNote(v.Note); err != nil {
		return nil, err
	}
	if !v.SecondSameDay {
		for _, e := range ix.log.Entries {
			if e.Kind == KindVisit && ix.live(e.ID) && e.Visit.PatientID == v.PatientID && e.Visit.Date == v.Date {
				return nil, fmt.Errorf("visit #%d is already recorded for this patient on %s; tick \"second session the same day\" only if there really were two", e.ID, v.Date)
			}
		}
	}
	v.Currency = currency
	return &v, nil
}

func checkNote(n SOAP) error {
	for _, s := range []string{n.S, n.O, n.A, n.P} {
		if len(s) > maxText {
			return fmt.Errorf("a SOAP section is longer than %d characters", maxText)
		}
	}
	return nil
}

func (ix *index) checkAssessment(in *Assessment, today string) (*Assessment, error) {
	if in == nil {
		return nil, fmt.Errorf("assessment details are missing")
	}
	a := *in
	var err error
	if err = ix.needPatient(a.PatientID); err != nil {
		return nil, err
	}
	if err = ix.needTherapist(a.TherapistID); err != nil {
		return nil, err
	}
	if a.Date, err = pastDay(a.Date, "the assessment date", today); err != nil {
		return nil, err
	}
	if len(a.Measures) == 0 || len(a.Measures) > 60 {
		return nil, fmt.Errorf("an assessment holds 1 to 60 measurements")
	}
	seen := map[string]int{}
	out := make([]Measure, len(a.Measures))
	for i, m := range a.Measures {
		c, err := m.Canonical()
		if err != nil {
			return nil, fmt.Errorf("measurement %d: %w", i+1, err)
		}
		if j, dup := seen[c.Key()]; dup {
			return nil, fmt.Errorf("measurements %d and %d are the same measure (%s); keep one", j+1, i+1, c.Label())
		}
		seen[c.Key()] = i
		out[i] = c
	}
	a.Measures = out
	return &a, nil
}

func (ix *index) checkHEP(in *HEP, today string) (*HEP, error) {
	if in == nil {
		return nil, fmt.Errorf("exercise plan details are missing")
	}
	h := *in
	var err error
	if err = ix.needPatient(h.PatientID); err != nil {
		return nil, err
	}
	if err = ix.needTherapist(h.TherapistID); err != nil {
		return nil, err
	}
	if h.Date, err = pastDay(h.Date, "the plan date", today); err != nil {
		return nil, err
	}
	if len(h.Exercises) == 0 || len(h.Exercises) > 30 {
		return nil, fmt.Errorf("a plan holds 1 to 30 exercises")
	}
	if h.Advice, err = optional(h.Advice, "the advice", 2000); err != nil {
		return nil, err
	}
	out := make([]Exercise, len(h.Exercises))
	for i, x := range h.Exercises {
		if x.Name, err = need(x.Name, fmt.Sprintf("exercise %d's name", i+1), 160); err != nil {
			return nil, err
		}
		if x.Notes, err = optional(x.Notes, "exercise notes", 500); err != nil {
			return nil, err
		}
		if x.Sets < 0 || x.Sets > 20 || x.Reps < 0 || x.Reps > 200 || x.HoldSec < 0 || x.HoldSec > 600 || x.PerDay < 0 || x.PerDay > 10 {
			return nil, fmt.Errorf("exercise %d: sets 0–20, reps 0–200, hold 0–600 seconds, times a day 0–10", i+1)
		}
		out[i] = x
	}
	h.Exercises = out
	return &h, nil
}

func (ix *index) checkHEPSent(in *HEPSent, today string) (*HEPSent, error) {
	if in == nil {
		return nil, fmt.Errorf("details are missing")
	}
	s := *in
	target, ok := ix.byID[s.HEPID]
	if !ok || target.Kind != KindHEP || !ix.live(s.HEPID) {
		return nil, fmt.Errorf("there is no current exercise plan #%d", s.HEPID)
	}
	if !sendChannels[s.Channel] {
		return nil, fmt.Errorf("say how it was given: whatsapp, sms, printed, in-person or other")
	}
	var err error
	if s.SentOn, err = pastDay(s.SentOn, "the day it was sent", today); err != nil {
		return nil, err
	}
	if s.SentOn < target.HEP.Date {
		return nil, fmt.Errorf("the plan is dated %s; it cannot have been sent on %s", target.HEP.Date, s.SentOn)
	}
	return &s, nil
}

func (ix *index) checkVoid(in *Void) (*Void, error) {
	if in == nil {
		return nil, fmt.Errorf("details are missing")
	}
	v := *in
	target, ok := ix.byID[v.Target]
	if !ok {
		return nil, fmt.Errorf("there is no entry #%d", v.Target)
	}
	if !voidable[target.Kind] {
		return nil, fmt.Errorf("a %s entry cannot be voided; update the details instead", target.Kind)
	}
	if by, gone := ix.voidedBy[v.Target]; gone {
		return nil, fmt.Errorf("entry #%d was already voided by #%d", v.Target, by)
	}
	var err error
	if v.Reason, err = need(v.Reason, "a reason", 500); err != nil {
		return nil, err
	}
	return &v, nil
}

func (ix *index) checkAddendum(in *Addendum) (*Addendum, error) {
	if in == nil {
		return nil, fmt.Errorf("details are missing")
	}
	a := *in
	target, ok := ix.byID[a.Target]
	if !ok || target.Kind != KindVisit || !ix.live(a.Target) {
		return nil, fmt.Errorf("there is no current visit #%d to amend", a.Target)
	}
	var err error
	if a.Reason, err = need(a.Reason, "a reason for the amendment", 500); err != nil {
		return nil, err
	}
	if err = checkNote(a.Note); err != nil {
		return nil, err
	}
	return &a, nil
}
