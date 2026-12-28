package physio

import (
	"fmt"
	"sort"
)

// Package flags. A package can carry more than one.
const (
	FlagExhausted     = "exhausted"      // every session used
	FlagExpiredUnused = "expired-unused" // lapsed with sessions left on it
	FlagExpiring      = "expiring"       // lapses within the warning window, sessions left
	FlagLow           = "low"            // at or under the low-sessions warning
	FlagNotStarted    = "not-started"    // cannot be drawn on yet
)

// PackageStatus is one package as of a day, worked out by replay.
type PackageStatus struct {
	ID                  int      `json:"id"`
	PatientID           int      `json:"patientId"`
	Name                string   `json:"name"`
	Sessions            int      `json:"sessions"`
	Used                int      `json:"used"`
	Remaining           int      `json:"remaining"`
	StartsOn            string   `json:"startsOn"`
	ValidUntil          string   `json:"validUntil"`
	PriceMinor          int64    `json:"priceMinor"`
	Currency            string   `json:"currency"`
	Price               string   `json:"price"`
	RemainingValueMinor int64    `json:"remainingValueMinor"`
	RemainingValue      string   `json:"remainingValue"`
	Flags               []string `json:"flags"`
	Voided              bool     `json:"voided"`
	VoidReason          string   `json:"voidReason,omitempty"`
	VisitIDs            []int    `json:"visitIds"`
}

// Wallet is everything about one patient's packages on a day.
type Wallet struct {
	PatientID  int             `json:"patientId"`
	AsOf       string          `json:"asOf"`
	Packages   []PackageStatus `json:"packages"`
	Usable     int             `json:"usable"`     // sessions that could be drawn on AsOf
	Uncovered  []int           `json:"uncovered"`  // package visits no package could cover
	RenewalDue bool            `json:"renewalDue"` // nothing usable left on AsOf after having had something
	Reasons    []string        `json:"reasons"`
}

// allocate assigns every live package-paid visit of one patient, up to asOf,
// to a package. Visits are taken in the order they happened (visit date,
// then entry number), not the order they were typed, so a visit recorded
// late gives the same totals as one recorded on the day. Each visit draws on
// the usable package that lapses first; a package with no end date is drawn
// last; ties go to the one that started first, then the one sold first. A
// visit no package covers on its own date is left uncovered — never drawn
// from a package outside its window.
func (ix *index) allocate(patientID int, asOf string) (assigned map[int]int, used map[int]int) {
	assigned, used = map[int]int{}, map[int]int{}
	var pkgs []*Entry
	var visits []*Entry
	for i := range ix.log.Entries {
		e := &ix.log.Entries[i]
		if !ix.live(e.ID) {
			continue
		}
		switch {
		case e.Kind == KindPackage && e.Package.PatientID == patientID:
			pkgs = append(pkgs, e)
		case e.Kind == KindVisit && e.Visit.PatientID == patientID && e.Visit.PayAs == PayPackage && e.Visit.Date <= asOf:
			visits = append(visits, e)
		}
	}
	sort.SliceStable(visits, func(i, j int) bool {
		if visits[i].Visit.Date != visits[j].Visit.Date {
			return visits[i].Visit.Date < visits[j].Visit.Date
		}
		return visits[i].ID < visits[j].ID
	})
	lapse := func(p *Package) string {
		if p.ValidUntil == "" {
			return "9999-12-31"
		}
		return p.ValidUntil
	}
	sort.SliceStable(pkgs, func(i, j int) bool {
		a, b := pkgs[i].Package, pkgs[j].Package
		if lapse(a) != lapse(b) {
			return lapse(a) < lapse(b)
		}
		if a.StartsOn != b.StartsOn {
			return a.StartsOn < b.StartsOn
		}
		return pkgs[i].ID < pkgs[j].ID
	})
	for _, v := range visits {
		assigned[v.ID] = 0
		for _, p := range pkgs {
			pk := p.Package
			if pk.StartsOn <= v.Visit.Date && v.Visit.Date <= lapse(pk) && used[p.ID] < pk.Sessions {
				assigned[v.ID] = p.ID
				used[p.ID]++
				break
			}
		}
	}
	return assigned, used
}

// Wallet reports a patient's packages on asOf.
func (l *Log) Wallet(patientID int, asOf string) Wallet {
	return l.index().wallet(patientID, asOf)
}

func (ix *index) wallet(patientID int, asOf string) Wallet {
	s := ix.log.Settings
	assigned, used := ix.allocate(patientID, asOf)
	w := Wallet{PatientID: patientID, AsOf: asOf, Packages: []PackageStatus{}, Uncovered: []int{}, Reasons: []string{}}
	byPkg := map[int][]int{}
	for vid, pid := range assigned {
		if pid == 0 {
			w.Uncovered = append(w.Uncovered, vid)
		} else {
			byPkg[pid] = append(byPkg[pid], vid)
		}
	}
	sort.Ints(w.Uncovered)
	hadAny := false
	for _, e := range ix.log.Entries {
		if e.Kind != KindPackage || e.Package.PatientID != patientID {
			continue
		}
		p := e.Package
		st := PackageStatus{ID: e.ID, PatientID: patientID, Name: p.Name, Sessions: p.Sessions, StartsOn: p.StartsOn,
			ValidUntil: p.ValidUntil, PriceMinor: p.PriceMinor, Currency: p.Currency, Price: FormatMoney(p.PriceMinor, p.Currency),
			Flags: []string{}, VisitIDs: byPkg[e.ID]}
		if st.VisitIDs == nil {
			st.VisitIDs = []int{}
		}
		sort.Ints(st.VisitIDs)
		if by, gone := ix.voidedBy[e.ID]; gone {
			st.Voided, st.VoidReason = true, ix.byID[by].Void.Reason
			w.Packages = append(w.Packages, st)
			continue
		}
		if p.StartsOn <= asOf {
			hadAny = true
		}
		st.Used = used[e.ID]
		st.Remaining = p.Sessions - st.Used
		st.RemainingValueMinor = ProRata(p.PriceMinor, st.Remaining, p.Sessions)
		st.RemainingValue = FormatMoney(st.RemainingValueMinor, p.Currency)
		lapsed := p.ValidUntil != "" && p.ValidUntil < asOf
		switch {
		case st.Remaining == 0:
			st.Flags = append(st.Flags, FlagExhausted)
		case lapsed:
			st.Flags = append(st.Flags, FlagExpiredUnused)
		case p.StartsOn > asOf:
			st.Flags = append(st.Flags, FlagNotStarted)
		default:
			w.Usable += st.Remaining
			if p.ValidUntil != "" && daysBetween(asOf, p.ValidUntil) <= s.ExpiryWarnDays {
				st.Flags = append(st.Flags, FlagExpiring)
			}
			if st.Remaining <= s.LowSessions {
				st.Flags = append(st.Flags, FlagLow)
			}
		}
		w.Packages = append(w.Packages, st)
	}
	if len(w.Uncovered) > 0 {
		w.Reasons = append(w.Reasons, fmt.Sprintf("%d visit(s) were marked \"from a package\" but no package covered them on their date: collect payment or sell a package dated to cover them", len(w.Uncovered)))
	}
	if hadAny && w.Usable == 0 {
		w.RenewalDue = true
		w.Reasons = append(w.Reasons, "no sessions left that can be used on "+asOf+": the next visit will not be covered")
	}
	for _, p := range w.Packages {
		for _, f := range p.Flags {
			switch f {
			case FlagExpiredUnused:
				w.Reasons = append(w.Reasons, fmt.Sprintf("%s lapsed on %s with %d session(s) unused (%s pro rata)", p.Name, p.ValidUntil, p.Remaining, p.RemainingValue))
			case FlagExpiring:
				w.Reasons = append(w.Reasons, fmt.Sprintf("%s lapses on %s with %d session(s) left", p.Name, p.ValidUntil, p.Remaining))
			case FlagLow:
				w.Reasons = append(w.Reasons, fmt.Sprintf("%s has %d session(s) left", p.Name, p.Remaining))
			}
		}
	}
	return w
}

// AlertRow is one patient on the renewals board.
type AlertRow struct {
	PatientID int      `json:"patientId"`
	Name      string   `json:"name"`
	FileNo    string   `json:"fileNo"`
	Severity  int      `json:"severity"` // 0 most urgent
	Level     string   `json:"level"`    // red, amber
	Usable    int      `json:"usable"`
	Uncovered int      `json:"uncovered"`
	Reasons   []string `json:"reasons"`
}

// Board is the renewals board, with the base it was worked out from, so an
// empty board can be told apart from an empty clinic.
type Board struct {
	AsOf            string     `json:"asOf"`
	Rows            []AlertRow `json:"rows"`
	Patients        int        `json:"patients"`
	LivePackages    int        `json:"livePackages"`
	NoPackage       []AlertRow `json:"noPackage"` // patients with visits but never a package, or no package at all
	LowSessions     int        `json:"lowSessions"`
	ExpiryWarnDays  int        `json:"expiryWarnDays"`
	CheckedPatients int        `json:"checkedPatients"`
}

// Alerts builds the renewals board for asOf.
func (l *Log) Alerts(asOf string) Board {
	ix := l.index()
	b := Board{AsOf: asOf, Rows: []AlertRow{}, NoPackage: []AlertRow{}, LowSessions: l.Settings.LowSessions, ExpiryWarnDays: l.Settings.ExpiryWarnDays}
	ids := make([]int, 0, len(ix.patients))
	for id := range ix.patients {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	b.Patients = len(ids)
	for _, id := range ids {
		p, _ := ix.patient(id)
		w := ix.wallet(id, asOf)
		b.CheckedPatients++
		live := 0
		for _, pk := range w.Packages {
			if !pk.Voided {
				live++
			}
		}
		b.LivePackages += live
		row := AlertRow{PatientID: id, Name: p.Name, FileNo: p.FileNo, Usable: w.Usable, Uncovered: len(w.Uncovered), Reasons: w.Reasons, Severity: 9}
		if live == 0 {
			if len(w.Uncovered) > 0 {
				row.Severity, row.Level = 0, "red"
				b.Rows = append(b.Rows, row)
			} else {
				row.Reasons = []string{"no package on record"}
				b.NoPackage = append(b.NoPackage, row)
			}
			continue
		}
		for _, pk := range w.Packages {
			for _, f := range pk.Flags {
				// An exhausted package is only news when nothing else is usable, which RenewalDue covers.
				sev := map[string]int{FlagExpiredUnused: 2, FlagExpiring: 3, FlagLow: 4}[f]
				if sev > 0 && sev < row.Severity {
					row.Severity = sev
				}
			}
		}
		if row.Uncovered > 0 {
			row.Severity = 0
		} else if w.RenewalDue && row.Severity > 1 {
			row.Severity = 1
		}
		if row.Severity == 9 {
			continue
		}
		row.Level = "amber"
		if row.Severity <= 1 {
			row.Level = "red"
		}
		b.Rows = append(b.Rows, row)
	}
	sort.SliceStable(b.Rows, func(i, j int) bool { return b.Rows[i].Severity < b.Rows[j].Severity })
	return b
}

// CoverageChange is a visit whose package changes between two versions of
// the log — what a back-dated visit, a void or a corrected package does to
// the visits already recorded.
type CoverageChange struct {
	VisitID     int    `json:"visitId"`
	PatientID   int    `json:"patientId"`
	Date        string `json:"date"`
	FromPackage int    `json:"fromPackage"` // 0 = not covered
	ToPackage   int    `json:"toPackage"`   // 0 = not covered
}

// CoverageChanges compares how every visit up to asOf is covered in before
// and after. A visit only in after (the one just recorded) and a visit only
// in before (the one just voided) are not listed: only the knock-on effects.
func CoverageChanges(before, after *Log, asOf string) []CoverageChange {
	bi, ai := before.index(), after.index()
	out := []CoverageChange{}
	ids := []int{}
	for id := range ai.patients {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, pid := range ids {
		was, _ := bi.allocate(pid, asOf)
		now, _ := ai.allocate(pid, asOf)
		vids := []int{}
		for vid := range was {
			vids = append(vids, vid)
		}
		sort.Ints(vids)
		for _, vid := range vids {
			to, still := now[vid]
			if !still {
				continue // the visit itself was voided: that is the change, not a side effect of it
			}
			if to != was[vid] {
				out = append(out, CoverageChange{VisitID: vid, PatientID: pid, Date: ai.byID[vid].Visit.Date, FromPackage: was[vid], ToPackage: to})
			}
		}
	}
	return out
}

// Clone is a deep copy, for trying an entry out before it is kept.
func (l *Log) Clone() *Log {
	c := &Log{Format: l.Format, Settings: l.Settings, Entries: make([]Entry, len(l.Entries))}
	copy(c.Entries, l.Entries) // entries are never mutated after Append, so sharing their pointers is safe
	return c
}
