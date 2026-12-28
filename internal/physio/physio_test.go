package physio

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

var clock = time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

type fixture struct {
	t   *testing.T
	log *Log
}

func newFixture(t *testing.T) *fixture { return &fixture{t: t, log: New()} }

func (f *fixture) add(e Entry) Entry {
	f.t.Helper()
	got, err := f.log.Append(e, clock)
	if err != nil {
		f.t.Fatalf("append %s: %v", e.Kind, err)
	}
	return got
}

func (f *fixture) refuse(e Entry, want string) {
	f.t.Helper()
	n := len(f.log.Entries)
	_, err := f.log.Append(e, clock)
	if err == nil || !strings.Contains(err.Error(), want) {
		f.t.Fatalf("want error containing %q, got %v", want, err)
	}
	if len(f.log.Entries) != n {
		f.t.Fatalf("a refused entry changed the log")
	}
}

func (f *fixture) therapist(name string, slots int, from string) int {
	return f.add(Entry{Kind: KindTherapist, Therapist: &Therapist{Name: name, SlotsPerWeek: slots, From: from}}).ID
}

func (f *fixture) patient(name, phone string) int {
	return f.add(Entry{Kind: KindPatient, Patient: &Patient{Name: name, Phone: phone}}).ID
}

func (f *fixture) pkg(pid, sessions int, price int64, from, until string) int {
	return f.add(Entry{Kind: KindPackage, Package: &Package{PatientID: pid, Name: "Pack", Sessions: sessions, PriceMinor: price, StartsOn: from, ValidUntil: until}}).ID
}

func (f *fixture) visit(pid, tid int, date string) int {
	return f.add(Entry{Kind: KindVisit, Visit: &Visit{PatientID: pid, TherapistID: tid, Date: date, PayAs: PayPackage, Note: SOAP{S: "s", O: "o", A: "a", P: "p"}}}).ID
}

// ---------- 1. sessions left is derived, and recording order does not matter ----------

func TestRemainingIsReplayedAndOrderIndependent(t *testing.T) {
	dates := []string{"2026-12-01", "2026-12-03", "2026-12-05", "2026-12-08", "2026-12-10"}
	run := func(order []int) Wallet {
		f := newFixture(t)
		th := f.therapist("Asha Rao", 30, "2026-01-01")
		p := f.patient("Ravi Kumar", "")
		f.pkg(p, 4, 400000, "2026-12-01", "2026-12-31")
		for _, i := range order {
			f.visit(p, th, dates[i])
		}
		w := f.log.Wallet(p, "2026-12-28")
		if len(w.Uncovered) == 1 && f.log.Entries[w.Uncovered[0]-1].Visit.Date != "2026-12-10" {
			t.Fatalf("order %v: the uncovered visit must be the last by date, got %s", order, f.log.Entries[w.Uncovered[0]-1].Visit.Date)
		}
		return w
	}
	inOrder := run([]int{0, 1, 2, 3, 4})
	late := run([]int{4, 2, 0, 3, 1}) // the 1 December visit typed in third
	if inOrder.Usable != 0 || len(inOrder.Uncovered) != 1 {
		t.Fatalf("4 sessions, 5 visits: want 0 usable and 1 uncovered, got %+v", inOrder)
	}
	if late.Usable != inOrder.Usable || len(late.Uncovered) != len(inOrder.Uncovered) || late.Packages[0].Used != inOrder.Packages[0].Used {
		t.Fatalf("order changed the totals: %+v vs %+v", inOrder, late)
	}
	// The uncovered visit is the last one by date in both cases, whichever was typed last.
	if !inOrder.RenewalDue || !late.RenewalDue {
		t.Fatal("an exhausted package with nothing else must be renewal due")
	}
}

func TestSameDayDuplicateRefusedUnlessConfirmed(t *testing.T) {
	f := newFixture(t)
	th := f.therapist("Asha Rao", 30, "2026-01-01")
	p := f.patient("Ravi Kumar", "")
	f.pkg(p, 10, 0, "2026-12-01", "")
	f.visit(p, th, "2026-12-02")
	f.refuse(Entry{Kind: KindVisit, Visit: &Visit{PatientID: p, TherapistID: th, Date: "2026-12-02", PayAs: PayPackage}}, "already recorded")
	f.add(Entry{Kind: KindVisit, Visit: &Visit{PatientID: p, TherapistID: th, Date: "2026-12-02", PayAs: PayPackage, SecondSameDay: true}})
	if w := f.log.Wallet(p, "2026-12-28"); w.Packages[0].Used != 2 {
		t.Fatalf("confirmed second session should draw a second session, used %d", w.Packages[0].Used)
	}
}

func TestVoidedVisitGivesTheSessionBack(t *testing.T) {
	f := newFixture(t)
	th := f.therapist("Asha Rao", 30, "2026-01-01")
	p := f.patient("Ravi Kumar", "")
	f.pkg(p, 3, 0, "2026-12-01", "")
	v := f.visit(p, th, "2026-12-02")
	f.refuse(Entry{Kind: KindVoid, Void: &Void{Target: v}}, "reason")
	f.add(Entry{Kind: KindVoid, Void: &Void{Target: v, Reason: "recorded against the wrong patient"}})
	if w := f.log.Wallet(p, "2026-12-28"); w.Usable != 3 {
		t.Fatalf("want 3 usable after the void, got %d", w.Usable)
	}
	f.refuse(Entry{Kind: KindVoid, Void: &Void{Target: v, Reason: "again"}}, "already voided")
	rec, _ := f.log.PatientRecord(p, "2026-12-28")
	if len(rec.Visits) != 1 || !rec.Visits[0].Voided {
		t.Fatal("a voided visit must stay in the record, marked voided")
	}
}

// ---------- 2. a visit draws only from a package whose window covers it ----------

func TestPackageWindowAndOrderOfDrawing(t *testing.T) {
	f := newFixture(t)
	th := f.therapist("Asha Rao", 30, "2026-01-01")
	p := f.patient("Ravi Kumar", "")
	old := f.pkg(p, 5, 0, "2026-10-01", "2026-10-31") // lapsed before the visits
	open := f.pkg(p, 5, 0, "2026-11-01", "")          // never lapses: drawn last
	soon := f.pkg(p, 2, 0, "2026-11-01", "2026-12-15")
	later := f.pkg(p, 5, 0, "2027-01-01", "") // not started
	f.visit(p, th, "2026-09-15")              // before every package
	for _, d := range []string{"2026-12-01", "2026-12-02", "2026-12-03"} {
		f.visit(p, th, d)
	}
	w := f.log.Wallet(p, "2026-12-28")
	used := map[int]int{}
	flags := map[int][]string{}
	for _, s := range w.Packages {
		used[s.ID], flags[s.ID] = s.Used, s.Flags
	}
	if used[old] != 0 || used[later] != 0 {
		t.Fatalf("a visit drew from a package outside its window: %v", used)
	}
	if used[soon] != 2 || used[open] != 1 {
		t.Fatalf("want the lapsing package used first (2) then the open one (1), got %v", used)
	}
	if len(w.Uncovered) != 1 {
		t.Fatalf("the September visit had no package and must be uncovered: %v", w.Uncovered)
	}
	if !has(flags[old], FlagExpiredUnused) || !has(flags[later], FlagNotStarted) || !has(flags[soon], FlagExhausted) {
		t.Fatalf("flags wrong: %v", flags)
	}
	if w.Usable != 4 || w.RenewalDue {
		t.Fatalf("4 sessions usable on the open package, not renewal due: %+v", w)
	}
}

func TestSeparatelyPaidVisitDoesNotDrawASession(t *testing.T) {
	f := newFixture(t)
	th := f.therapist("Asha Rao", 30, "2026-01-01")
	p := f.patient("Ravi Kumar", "")
	f.pkg(p, 2, 0, "2026-12-01", "")
	f.refuse(Entry{Kind: KindVisit, Visit: &Visit{PatientID: p, TherapistID: th, Date: "2026-12-02", PayAs: PaySeparate}}, "amount")
	f.add(Entry{Kind: KindVisit, Visit: &Visit{PatientID: p, TherapistID: th, Date: "2026-12-02", PayAs: PaySeparate, AmountMinor: 80000}})
	f.add(Entry{Kind: KindVisit, Visit: &Visit{PatientID: p, TherapistID: th, Date: "2026-12-03", PayAs: PayNoCharge}})
	f.refuse(Entry{Kind: KindVisit, Visit: &Visit{PatientID: p, TherapistID: th, Date: "2026-12-04", PayAs: "package please"}}, "how the visit is paid")
	if w := f.log.Wallet(p, "2026-12-28"); w.Usable != 2 {
		t.Fatalf("paid and free visits must not draw a session, usable %d", w.Usable)
	}
}

// ---------- 3. a correction names the visits it moves ----------

func TestVoidingAPackageNamesTheVisitsItMoves(t *testing.T) {
	f := newFixture(t)
	th := f.therapist("Asha Rao", 30, "2026-01-01")
	p := f.patient("Ravi Kumar", "")
	wrong := f.pkg(p, 10, 0, "2026-12-01", "") // typed 10, should have been 2
	v1 := f.visit(p, th, "2026-12-02")
	v2 := f.visit(p, th, "2026-12-03")
	v3 := f.visit(p, th, "2026-12-04")
	before := f.log.Clone()
	f.add(Entry{Kind: KindVoid, Void: &Void{Target: wrong, Reason: "sessions typed wrongly"}})
	right := f.pkg(p, 2, 0, "2026-12-01", "")
	changes := CoverageChanges(before, f.log, "2026-12-28")
	if len(changes) != 3 {
		t.Fatalf("want all three visits listed, got %+v", changes)
	}
	want := map[int]int{v1: right, v2: right, v3: 0}
	for _, c := range changes {
		if c.FromPackage != wrong || c.ToPackage != want[c.VisitID] {
			t.Fatalf("visit %d: from %d to %d, want from %d to %d", c.VisitID, c.FromPackage, c.ToPackage, wrong, want[c.VisitID])
		}
	}
	if len(CoverageChanges(f.log, f.log.Clone(), "2026-12-28")) != 0 {
		t.Fatal("an unchanged log must report no changes")
	}
}

func TestLateRecordedEarlierVisitShiftsLaterOne(t *testing.T) {
	f := newFixture(t)
	th := f.therapist("Asha Rao", 30, "2026-01-01")
	p := f.patient("Ravi Kumar", "")
	f.pkg(p, 1, 0, "2026-12-01", "")
	later := f.visit(p, th, "2026-12-10")
	before := f.log.Clone()
	f.visit(p, th, "2026-12-05")
	ch := CoverageChanges(before, f.log, "2026-12-28")
	if len(ch) != 1 || ch[0].VisitID != later || ch[0].ToPackage != 0 {
		t.Fatalf("the 10 December visit should lose its cover, got %+v", ch)
	}
}

// ---------- 4. the board never reads as all clear by accident ----------

func TestBoardSaysWhatItIsBasedOn(t *testing.T) {
	f := newFixture(t)
	b := f.log.Alerts("2026-12-28")
	if len(b.Rows) != 0 || b.Patients != 0 || b.LivePackages != 0 {
		t.Fatalf("empty clinic: %+v", b)
	}
	th := f.therapist("Asha Rao", 30, "2026-01-01")
	none := f.patient("No Package", "")
	walkin := f.patient("Walk In", "")
	f.visit(walkin, th, "2026-12-20") // marked package, has none
	low := f.patient("Low Sessions", "")
	f.pkg(low, 5, 0, "2026-12-01", "")
	f.visit(low, th, "2026-12-02")
	f.visit(low, th, "2026-12-03")
	f.visit(low, th, "2026-12-04") // 2 left = the default warning
	exp := f.patient("Expiring Soon", "")
	f.pkg(exp, 5, 0, "2026-12-01", "2027-01-05")
	fine := f.patient("Plenty Left", "")
	f.pkg(fine, 10, 0, "2026-12-01", "")

	b = f.log.Alerts("2026-12-28")
	if b.Patients != 5 || b.LivePackages != 3 {
		t.Fatalf("base counts wrong: %+v", b)
	}
	if len(b.NoPackage) != 1 || b.NoPackage[0].PatientID != none {
		t.Fatalf("the patient with no package and no visits belongs in the no-package list: %+v", b.NoPackage)
	}
	if len(b.Rows) != 3 || b.Rows[0].PatientID != walkin || b.Rows[0].Level != "red" {
		t.Fatalf("an uncovered visit must top the board in red: %+v", b.Rows)
	}
	for _, r := range b.Rows {
		if r.PatientID == fine {
			t.Fatal("a healthy package must not be on the board")
		}
		if len(r.Reasons) == 0 {
			t.Fatalf("row without a reason: %+v", r)
		}
	}
}

func TestExpiredUnusedAndRemainingValueRounding(t *testing.T) {
	f := newFixture(t)
	p := f.patient("Ravi Kumar", "")
	f.pkg(p, 3, 100000, "2026-11-01", "2026-11-30") // ₹1,000 for 3: a third is 333.333…
	w := f.log.Wallet(p, "2026-12-28")
	s := w.Packages[0]
	if !has(s.Flags, FlagExpiredUnused) || s.RemainingValueMinor != 100000 {
		t.Fatalf("%+v", s)
	}
	if !w.RenewalDue {
		t.Fatal("a lapsed package with nothing else usable is renewal due")
	}
	if got := ProRata(100000, 1, 3); got != 33333 {
		t.Fatalf("1/3 of 1000.00 rounds half up to 333.33, got %d", got)
	}
	if got := ProRata(100, 1, 200); got != 1 {
		t.Fatalf("half a paisa rounds up to 1, got %d", got)
	}
	if got := ProRata(100000, 0, 3); got != 0 {
		t.Fatal("no sessions left has no value")
	}
}

// ---------- 5. progress reads the right way round ----------

func TestProgressDirectionSidesAndSpellings(t *testing.T) {
	f := newFixture(t)
	th := f.therapist("Asha Rao", 30, "2026-01-01")
	p := f.patient("Ravi Kumar", "")
	assess := func(date string, ms ...Measure) {
		f.add(Entry{Kind: KindAssessment, Assessment: &Assessment{PatientID: p, TherapistID: th, Date: date, Measures: ms}})
	}
	// typed in the reverse order of the dates
	assess("2026-12-20",
		Measure{Kind: MeasurePain, Value: "3"},
		Measure{Kind: MeasureROM, Name: "knee-flexion", Side: "R", Value: "95"},
		Measure{Kind: MeasureROM, Name: "Knee flexion", Side: "L", Value: "120"},
		Measure{Kind: MeasureMMT, Name: "Quadriceps", Side: "R", Value: "4+"},
		Measure{Kind: MeasureScore, Name: "ODI %", Value: "22", Better: "lower"},
		Measure{Kind: MeasureROM, Name: "Shoulder abduction", Value: "150"},
	)
	assess("2026-12-01",
		Measure{Kind: MeasurePain, Value: "7"},
		Measure{Kind: MeasureROM, Name: "Knee Flexion", Side: "R", Value: "100"},
		Measure{Kind: MeasureMMT, Name: "quadriceps", Side: "right", Value: "4-"},
		Measure{Kind: MeasureScore, Name: "ODI%", Value: "40", Better: "lower"},
	)
	got := map[string]Trend{}
	for _, tr := range f.log.Progress(p) {
		got[tr.Label] = tr
	}
	if tr := got["Pain"]; tr.Verdict != "better" || tr.Change != "-4 points" {
		t.Fatalf("pain 7 → 3 is better by 4: %+v", tr)
	}
	r := got["Knee Flexion (R)"]
	if r.Verdict != "worse" || r.Change != "-5 degrees" || len(r.Spelled) != 2 {
		t.Fatalf("right knee 100 → 95 is worse, both spellings folded: %+v", r)
	}
	if l := got["Knee flexion (L)"]; l.Verdict != "single" {
		t.Fatalf("the left knee has one reading and must never be compared with the right: %+v", l)
	}
	if m := got["quadriceps (R)"]; m.Verdict != "better" || m.Change != "+2 steps" {
		t.Fatalf("MMT 4- → 4+ is two steps up: %+v", m)
	}
	if s := got["ODI%"]; s.Verdict != "better" || s.Change != "-18 points" {
		t.Fatalf("ODI 40 → 22 with lower better is better: %+v", s)
	}
	if s := got["Shoulder abduction"]; s.Verdict != "single" || s.Change != "" {
		t.Fatalf("one reading reports no change at all: %+v", s)
	}
}

func TestScoreDirectionConflictIsNotCompared(t *testing.T) {
	f := newFixture(t)
	th := f.therapist("Asha Rao", 30, "2026-01-01")
	p := f.patient("Ravi Kumar", "")
	for i, b := range []string{"higher", "lower"} {
		f.add(Entry{Kind: KindAssessment, Assessment: &Assessment{PatientID: p, TherapistID: th, Date: []string{"2026-12-01", "2026-12-10"}[i],
			Measures: []Measure{{Kind: MeasureScore, Name: "LEFS", Value: "40", Better: b}}}})
	}
	if tr := f.log.Progress(p)[0]; tr.Verdict != "not-compared" {
		t.Fatalf("want not-compared, got %+v", tr)
	}
}

func TestMeasureValidation(t *testing.T) {
	bad := []Measure{
		{Kind: MeasurePain, Value: "11"},
		{Kind: MeasurePain, Value: "4.5"},
		{Kind: MeasureMMT, Name: "Quads", Value: "6"},
		{Kind: MeasureMMT, Name: "Quads", Value: "5+"},
		{Kind: MeasureMMT, Name: "Quads", Value: "0-"},
		{Kind: MeasureROM, Name: "Knee", Value: "400"},
		{Kind: MeasureROM, Name: "Knee", Value: "90.25"},
		{Kind: MeasureROM, Name: "", Value: "90"},
		{Kind: MeasureScore, Name: "ODI", Value: "20"}, // no direction
		{Kind: MeasureROM, Name: "Knee", Side: "both", Value: "90"},
		{Kind: "strength", Name: "Knee", Value: "9"},
	}
	for _, m := range bad {
		if _, err := m.Canonical(); err == nil {
			t.Errorf("%+v should be refused", m)
		}
	}
	m, err := Measure{Kind: MeasureMMT, Name: "Quads", Value: "4−"}.Canonical()
	if err != nil || m.Value != "4-" {
		t.Fatalf("a typographic minus should be read as -: %v %v", m, err)
	}
	if m, _ := (Measure{Kind: MeasureROM, Name: "Knee", Value: "-5"}).Canonical(); m.Value != "-5" {
		t.Fatal("an extension lag is a negative range and is allowed")
	}
}

// ---------- 6. notes are amended, never rewritten ----------

func TestAddendumSupersedesButKeepsOriginal(t *testing.T) {
	f := newFixture(t)
	th := f.therapist("Asha Rao", 30, "2026-01-01")
	p := f.patient("Ravi Kumar", "")
	v := f.add(Entry{Kind: KindVisit, Visit: &Visit{PatientID: p, TherapistID: th, Date: "2026-12-02", PayAs: PayNoCharge, Note: SOAP{S: "knee pain"}}}).ID
	f.refuse(Entry{Kind: KindAddendum, Addendum: &Addendum{Target: v, Note: SOAP{S: "x"}}}, "reason")
	a := f.add(Entry{Kind: KindAddendum, Addendum: &Addendum{Target: v, Reason: "completed the note", Note: SOAP{S: "knee pain 6/10", O: "flexion 100", A: "improving", P: "progress squats"}}}).ID
	rec, _ := f.log.PatientRecord(p, "2026-12-28")
	vv := rec.Visits[0]
	if !vv.Amended || vv.Original.S != "knee pain" || vv.Note.P != "progress squats" || len(vv.Missing) != 0 {
		t.Fatalf("%+v", vv)
	}
	f.add(Entry{Kind: KindVoid, Void: &Void{Target: a, Reason: "wrong visit"}})
	rec, _ = f.log.PatientRecord(p, "2026-12-28")
	if rec.Visits[0].Amended || len(rec.Visits[0].Missing) != 3 || !rec.Visits[0].Addenda[0].Voided {
		t.Fatalf("voiding the addendum must restore the original note: %+v", rec.Visits[0])
	}
	f.refuse(Entry{Kind: KindVoid, Void: &Void{Target: p, Reason: "x"}}, "cannot be voided")
}

func TestFutureAndImpossibleDatesRefused(t *testing.T) {
	f := newFixture(t)
	th := f.therapist("Asha Rao", 30, "2026-01-01")
	p := f.patient("Ravi Kumar", "")
	f.refuse(Entry{Kind: KindVisit, Visit: &Visit{PatientID: p, TherapistID: th, Date: "2026-12-29", PayAs: PayNoCharge}}, "after today")
	f.refuse(Entry{Kind: KindVisit, Visit: &Visit{PatientID: p, TherapistID: th, Date: "2026-02-30", PayAs: PayNoCharge}}, "not a real date")
	f.refuse(Entry{Kind: KindVisit, Visit: &Visit{PatientID: 99, TherapistID: th, Date: "2026-12-01", PayAs: PayNoCharge}}, "choose a patient")
	f.refuse(Entry{Kind: KindPackage, Package: &Package{PatientID: p, Name: "x", Sessions: 5, StartsOn: "2026-12-10", ValidUntil: "2026-12-01"}}, "before it starts")
	e := f.add(Entry{ID: 77, RecordedAt: "2001-01-01T00:00:00Z", Kind: KindVisit, Visit: &Visit{PatientID: p, TherapistID: th, Date: "2026-12-28", PayAs: PayNoCharge}})
	if e.ID != 3 || e.RecordedAt != "2026-12-28T10:00:00Z" {
		t.Fatalf("the caller must not set the entry number or recording time: %+v", e)
	}
}

// ---------- 7. one person typed two ways ----------

func TestLookAlikePatientsAndTherapistsRefused(t *testing.T) {
	f := newFixture(t)
	f.therapist("Asha Rao", 30, "2026-01-01")
	f.refuse(Entry{Kind: KindTherapist, Therapist: &Therapist{Name: "asha  rao.", From: "2026-01-01"}}, "already on the list")
	p := f.patient("Ravi Kumar", "+91 98450 12345")
	f.refuse(Entry{Kind: KindPatient, Patient: &Patient{Name: "R. Kumar", Phone: "919845012345"}}, "looks like patient")
	f.refuse(Entry{Kind: KindPatient, Patient: &Patient{Name: "ravi-kumar"}}, "looks like patient")
	f.add(Entry{Kind: KindPatient, Patient: &Patient{Name: "Ravi Kumar", DuplicateOK: true}})
	// updating the same patient is not a duplicate of itself
	f.add(Entry{Kind: KindPatient, Patient: &Patient{Of: p, Name: "Ravi Kumar S", Phone: "919845012345", DuplicateOK: true}})
	rec, _ := f.log.PatientRecord(p, "2026-12-28")
	if rec.Patient.Name != "Ravi Kumar S" || len(rec.Versions) != 2 {
		t.Fatalf("an update is a new version, the old one kept: %+v", rec.Versions)
	}
}

// ---------- 8. utilisation ----------

func TestUtilisationCapacityByDateAndRounding(t *testing.T) {
	f := newFixture(t)
	a := f.therapist("Asha Rao", 21, "2026-12-01")
	a2 := f.add(Entry{Kind: KindTherapist, Therapist: &Therapist{Of: a, Name: "Asha Rao", SlotsPerWeek: 14, From: "2026-12-08"}})
	_ = a2
	b := f.therapist("Ben Cruz", 0, "2026-12-01")
	p := f.patient("Ravi Kumar", "")
	q := f.patient("Mira Das", "")
	f.add(Entry{Kind: KindVisit, Visit: &Visit{PatientID: p, TherapistID: a, Date: "2026-12-02", PayAs: PayNoCharge, Note: SOAP{S: "x", O: "x", A: "x", P: "x"}}})
	f.add(Entry{Kind: KindVisit, Visit: &Visit{PatientID: q, TherapistID: a, Date: "2026-12-09", PayAs: PayNoCharge}}) // empty note
	gone := f.add(Entry{Kind: KindVisit, Visit: &Visit{PatientID: q, TherapistID: a, Date: "2026-12-10", PayAs: PayNoCharge}})
	f.add(Entry{Kind: KindVoid, Void: &Void{Target: gone.ID, Reason: "did not attend"}})
	f.add(Entry{Kind: KindVisit, Visit: &Visit{PatientID: p, TherapistID: b, Date: "2026-12-03", PayAs: PayNoCharge}})

	u, err := f.log.Utilisation("2026-12-01", "2026-12-14")
	if err != nil {
		t.Fatal(err)
	}
	// Asha: 7 days at 21/week (21 slots) + 7 days at 14/week (14 slots) = 35 slots; 2 sessions = 5.7%.
	ra := u.Rows[0]
	if ra.Sessions != 2 || ra.Patients != 2 || ra.Incomplete != 1 || ra.Capacity != "35" || ra.Utilisation != "5.7%" {
		t.Fatalf("Asha: %+v", ra)
	}
	if rb := u.Rows[1]; rb.Utilisation != "" || rb.CapacityNote == "" {
		t.Fatalf("no capacity must give no percentage and say why: %+v", rb)
	}
	if u.Total.Sessions != 3 || u.Total.Capacity != "35" || u.Total.Utilisation != "8.6%" {
		t.Fatalf("total: %+v", u.Total)
	}
	u, _ = f.log.Utilisation("2026-11-28", "2026-12-01")
	if u.Rows[0].DaysNoSlots != 3 || u.Rows[0].Capacity != "3" || u.Rows[0].CapacityNote == "" {
		t.Fatalf("days before any capacity count as zero and are named: %+v", u.Rows[0])
	}
	if _, err := f.log.Utilisation("2026-12-10", "2026-12-01"); err == nil {
		t.Fatal("a backwards period must be refused")
	}
}

// ---------- 9. home exercises are prepared, never shown as sent ----------

func TestPlanPreparedUntilMarkedSent(t *testing.T) {
	f := newFixture(t)
	f.log.Settings.Clinic = "Movewell Physio"
	th := f.therapist("Asha Rao", 30, "2026-01-01")
	p := f.patient("Ravi Kumar", "+63 917 123 4567")
	first := f.add(Entry{Kind: KindHEP, HEP: &HEP{PatientID: p, TherapistID: th, Date: "2026-12-01", Exercises: []Exercise{{Name: "Quad sets", Sets: 3, Reps: 10, HoldSec: 5}}}}).ID
	second := f.add(Entry{Kind: KindHEP, HEP: &HEP{PatientID: p, TherapistID: th, Date: "2026-12-10", Exercises: []Exercise{{Name: "Straight leg raise", Sets: 2, Reps: 15, PerDay: 2, Notes: "Slowly & controlled"}}}}).ID
	rec, _ := f.log.PatientRecord(p, "2026-12-28")
	status := map[int]HEPView{}
	for _, h := range rec.Plans {
		status[h.ID] = h
	}
	if status[second].Status != "prepared" || status[first].Status != "superseded" {
		t.Fatalf("%v %v", status[second].Status, status[first].Status)
	}
	link := status[second].WhatsApp
	if !strings.HasPrefix(link, "https://wa.me/639171234567?text=") || strings.Contains(link, "+") || !strings.Contains(link, "%26") {
		t.Fatalf("bad link %s", link)
	}
	if strings.Contains(status[second].Message, "Kumar") {
		t.Fatal("the message carries the first name only")
	}
	f.refuse(Entry{Kind: KindHEPSent, HEPSent: &HEPSent{HEPID: second, Channel: "whatsapp", SentOn: "2026-12-09"}}, "cannot have been sent")
	f.add(Entry{Kind: KindHEPSent, HEPSent: &HEPSent{HEPID: second, Channel: "whatsapp", SentOn: "2026-12-10"}})
	rec, _ = f.log.PatientRecord(p, "2026-12-28")
	for _, h := range rec.Plans {
		if h.ID == second && h.Status != "marked-sent" {
			t.Fatalf("want marked-sent, got %s", h.Status)
		}
	}
}

func TestPhoneNeedsCountryCode(t *testing.T) {
	for _, bad := range []string{"9845012345", "09171234567", "98450-12345x"} {
		if _, err := NormalisePhone(bad); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
	if got, _ := NormalisePhone("+91 (98450) 12345"); got != "919845012345" {
		t.Fatalf("got %q", got)
	}
	if got, err := NormalisePhone(""); got != "" || err != nil {
		t.Fatal("no phone is allowed")
	}
	if WhatsAppLink("", "hi") != "" {
		t.Fatal("no phone, no link")
	}
}

// ---------- money ----------

func TestMoney(t *testing.T) {
	ok := map[string]int64{"12000": 1200000, "12,000.5": 1200050, "0.05": 5, ".5": 50, "1,50,000.00": 15000000}
	for in, want := range ok {
		if got, err := ParseMoney(in); err != nil || got != want {
			t.Errorf("%q: got %d %v, want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "-5", "1.234", "12.", "abc", "1e3"} {
		if _, err := ParseMoney(bad); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
	if s := FormatMoney(1200050, "INR"); s != "INR 12,000.50" {
		t.Fatal(s)
	}
	if s := FormatMoney(5, "PHP"); s != "PHP 0.05" {
		t.Fatal(s)
	}
}

// ---------- the data file holds up ----------

func TestCheckAcceptsItsOwnLogAndRefusesADamagedOne(t *testing.T) {
	f := newFixture(t)
	th := f.therapist("Asha Rao", 30, "2026-01-01")
	p := f.patient("Ravi Kumar", "")
	f.pkg(p, 3, 0, "2026-12-01", "")
	v := f.visit(p, th, "2026-12-28")
	f.add(Entry{Kind: KindVoid, Void: &Void{Target: v, Reason: "wrong day"}})
	raw, _ := json.Marshal(f.log)
	var back Log
	if err := json.Unmarshal(raw, &back); err != nil || back.Check() != nil {
		t.Fatalf("own log must check clean: %v", back.Check())
	}
	back.Entries = append(back.Entries[:2], back.Entries[3:]...) // a line lost
	if err := back.Check(); err == nil {
		t.Fatal("a log with a missing entry must be refused")
	}
	var tampered Log
	_ = json.Unmarshal(raw, &tampered)
	tampered.Entries[2].Package.ValidUntil = "2026-11-01" // ends before it starts
	if err := tampered.Check(); err == nil {
		t.Fatal("an entry the tool would never have written must be refused")
	}
}

func has(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func TestVoidingAVisitListsOnlyKnockOnChanges(t *testing.T) {
	f := newFixture(t)
	th := f.therapist("Asha Rao", 30, "2026-01-01")
	p := f.patient("Ravi Kumar", "")
	f.pkg(p, 1, 0, "2026-12-01", "")
	first := f.visit(p, th, "2026-12-02")
	second := f.visit(p, th, "2026-12-03") // uncovered
	before := f.log.Clone()
	f.add(Entry{Kind: KindVoid, Void: &Void{Target: first, Reason: "did not attend"}})
	ch := CoverageChanges(before, f.log, "2026-12-28")
	if len(ch) != 1 || ch[0].VisitID != second || ch[0].FromPackage != 0 || ch[0].ToPackage != 3 {
		t.Fatalf("only the 3 December visit moves, onto the freed session: %+v", ch)
	}
}
