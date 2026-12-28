package physio

import (
	"fmt"
	"sort"
	"strings"
)

// Measure kinds. Which way is "better" is fixed by the kind, except for a
// named score, where the therapist says which way it runs and that choice is
// kept inside the reading itself.
const (
	MeasureROM   = "rom"   // range of motion, degrees, higher is better
	MeasureMMT   = "mmt"   // manual muscle test, MRC grade 0–5, higher is better
	MeasurePain  = "pain"  // numeric pain rating 0–10, lower is better
	MeasureScore = "score" // any named outcome score; the therapist sets the direction
)

// Measure is one reading. Value is as typed, checked and rewritten in its
// canonical form; it is never held as a float.
type Measure struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Side   string `json:"side"` // "", "L" or "R"
	Value  string `json:"value"`
	Better string `json:"better"` // "higher" or "lower"; fixed for every kind but score
}

// Canonical checks a reading and returns it in stored form.
func (m Measure) Canonical() (Measure, error) {
	m.Name = strings.TrimSpace(m.Name)
	m.Value = strings.TrimSpace(m.Value)
	switch strings.ToUpper(strings.TrimSpace(m.Side)) {
	case "":
		m.Side = ""
	case "L", "LEFT":
		m.Side = "L"
	case "R", "RIGHT":
		m.Side = "R"
	default:
		return m, fmt.Errorf("side %q: use L, R or leave it empty", m.Side)
	}
	if m.Name == "" {
		if m.Kind != MeasurePain {
			return m, fmt.Errorf("name what was measured, for example \"knee flexion\"")
		}
		m.Name = "Pain"
	}
	if len(m.Name) > 120 {
		return m, fmt.Errorf("the measure name is too long")
	}
	switch m.Kind {
	case MeasureROM:
		v, err := tenths(m.Value)
		if err != nil {
			return m, err
		}
		if v < -900 || v > 3600 {
			return m, fmt.Errorf("%s degrees is not a range of motion (-90 to 360)", m.Value)
		}
		m.Value, m.Better = formatTenths(v), "higher"
	case MeasureMMT:
		m.Value = strings.ReplaceAll(m.Value, "−", "-")
		if _, err := mmtRank(m.Value); err != nil {
			return m, err
		}
		m.Better = "higher"
	case MeasurePain:
		v, err := tenths(m.Value)
		if err != nil || v%10 != 0 || v < 0 || v > 100 {
			return m, fmt.Errorf("pain %q: the numeric rating is a whole number from 0 to 10", m.Value)
		}
		m.Value, m.Better = formatTenths(v), "lower"
	case MeasureScore:
		v, err := tenths(m.Value)
		if err != nil {
			return m, err
		}
		if m.Better != "higher" && m.Better != "lower" {
			return m, fmt.Errorf("say whether a higher or a lower %s is better", m.Name)
		}
		m.Value = formatTenths(v)
	default:
		return m, fmt.Errorf("%q is not a kind of measurement: use rom, mmt, pain or score", m.Kind)
	}
	return m, nil
}

// mmtRank puts an MRC grade, with the optional + and − some clinics use, on
// one ordinal scale: 4− < 4 < 4+ < 5−. The grade is ordinal, so a difference
// is reported in steps, never as arithmetic on the grade itself.
func mmtRank(raw string) (int, error) {
	s := strings.ReplaceAll(strings.TrimSpace(raw), "−", "-")
	if s == "" || s[0] < '0' || s[0] > '5' || len(s) > 2 {
		return 0, fmt.Errorf("MMT grade %q: use 0 to 5, optionally with + or - (for example 4-)", raw)
	}
	r := int(s[0]-'0') * 3
	if len(s) == 2 {
		switch {
		case s[1] == '+' && s[0] >= '1' && s[0] <= '4':
			r++
		case s[1] == '-' && s[0] >= '1':
			r--
		default:
			return 0, fmt.Errorf("MMT grade %q: use 0 to 5, optionally with + or - (for example 4-)", raw)
		}
	}
	return r, nil
}

// Key is what makes two readings the same measure: the kind, the name folded
// (case, spaces and punctuation removed) and the side. Left and right are
// never compared with each other.
func (m Measure) Key() string { return m.Kind + "|" + Fold(m.Name) + "|" + m.Side }

func (m Measure) Label() string {
	if m.Side == "" {
		return m.Name
	}
	return m.Name + " (" + m.Side + ")"
}

func (m Measure) rank() int64 {
	if m.Kind == MeasureMMT {
		r, _ := mmtRank(m.Value)
		return int64(r)
	}
	v, _ := tenths(m.Value)
	return v
}

// Reading is one measurement in the progress view.
type Reading struct {
	AssessmentID int    `json:"assessmentId"`
	Date         string `json:"date"`
	Value        string `json:"value"`
	Name         string `json:"name"`
}

// Trend compares the first and the latest reading of one measure.
type Trend struct {
	Kind     string    `json:"kind"`
	Label    string    `json:"label"`
	Spelled  []string  `json:"spelled"` // every spelling folded into this measure
	Better   string    `json:"better"`
	Readings []Reading `json:"readings"`
	Change   string    `json:"change"`  // e.g. "+20 degrees", "-3 points", "+2 steps"
	Verdict  string    `json:"verdict"` // better, worse, same, single, not-compared
	Why      string    `json:"why"`
}

// Progress lists every measure a patient has had, oldest reading first,
// reading only live assessments. A measure taken once reports no change at
// all rather than "no change".
func (l *Log) Progress(patientID int) []Trend {
	ix := l.index()
	type acc struct {
		t       Trend
		betters map[string]bool
		first   Measure
		last    Measure
		spelled map[string]bool
	}
	byKey := map[string]*acc{}
	order := []string{}
	type row struct {
		date string
		id   int
		m    Measure
	}
	rows := []row{}
	for _, e := range l.Entries {
		if e.Kind != KindAssessment || e.Assessment.PatientID != patientID || !ix.live(e.ID) {
			continue
		}
		for _, m := range e.Assessment.Measures {
			rows = append(rows, row{e.Assessment.Date, e.ID, m})
		}
	}
	// By the date the measurement was taken, not the order it was typed in.
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].date != rows[j].date {
			return rows[i].date < rows[j].date
		}
		return rows[i].id < rows[j].id
	})
	for _, r := range rows {
		k := r.m.Key()
		a, ok := byKey[k]
		if !ok {
			a = &acc{t: Trend{Kind: r.m.Kind, Label: r.m.Label()}, betters: map[string]bool{}, first: r.m, spelled: map[string]bool{}}
			byKey[k] = a
			order = append(order, k)
		}
		a.betters[r.m.Better] = true
		a.last = r.m
		if !a.spelled[r.m.Name] {
			a.spelled[r.m.Name] = true
			a.t.Spelled = append(a.t.Spelled, r.m.Name)
		}
		a.t.Readings = append(a.t.Readings, Reading{AssessmentID: r.id, Date: r.date, Value: r.m.Value, Name: r.m.Name})
	}
	out := []Trend{}
	for _, k := range order {
		a := byKey[k]
		t := a.t
		t.Better = a.first.Better
		switch {
		case len(t.Readings) < 2:
			t.Verdict, t.Why = "single", "Only one reading so far: there is nothing to compare it with."
		case len(a.betters) > 1:
			t.Verdict, t.Why = "not-compared", "Readings of this score disagree on whether higher or lower is better, so they are not compared. Check how the score runs."
		default:
			d := a.last.rank() - a.first.rank()
			t.Change = changeText(a.first.Kind, d)
			improved := (t.Better == "higher" && d > 0) || (t.Better == "lower" && d < 0)
			switch {
			case d == 0:
				t.Verdict = "same"
			case improved:
				t.Verdict = "better"
			default:
				t.Verdict = "worse"
			}
			t.Why = fmt.Sprintf("First reading %s on %s, latest %s on %s; %s is better. Whether the change matters clinically is your judgement: this tool applies no threshold.",
				t.Readings[0].Value, t.Readings[0].Date, t.Readings[len(t.Readings)-1].Value, t.Readings[len(t.Readings)-1].Date, t.Better)
		}
		out = append(out, t)
	}
	return out
}

func changeText(kind string, d int64) string {
	sign := "+"
	if d < 0 {
		sign = ""
	}
	switch kind {
	case MeasureROM:
		return sign + formatTenths(d) + " degrees"
	case MeasureMMT:
		if d == 1 || d == -1 {
			return fmt.Sprintf("%s%d step", sign, d)
		}
		return fmt.Sprintf("%s%d steps", sign, d)
	default:
		return sign + formatTenths(d) + " points"
	}
}
