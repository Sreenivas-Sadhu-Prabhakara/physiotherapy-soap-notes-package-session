package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/physiotherapy-soap-notes-package-session/internal/physio"
)

const maxBodyBytes = 1 << 20

// Server wires the local interface and the JSON API over one Store. All
// working-out is in package physio; this layer reads requests, takes the
// clock, and writes answers.
type Server struct {
	store *Store
	ui    fs.FS
	now   func() time.Time
	mux   *http.ServeMux
}

func NewServer(store *Store, ui fs.FS, now func() time.Time) *Server {
	s := &Server{store: store, ui: ui, now: now, mux: http.NewServeMux()}
	s.mux.Handle("GET /", http.FileServerFS(ui))
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/alerts", s.handleAlerts)
	s.mux.HandleFunc("GET /api/patient", s.handlePatient)
	s.mux.HandleFunc("GET /api/utilisation", s.handleUtilisation)
	s.mux.HandleFunc("GET /api/backup.json", s.handleBackup)
	s.mux.HandleFunc("POST /api/entry", s.handleEntry)
	s.mux.HandleFunc("POST /api/preview", s.handlePreview)
	s.mux.HandleFunc("PUT /api/settings", s.handleSettings)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	// A page in another tab cannot post to this tool: writes must come from its own origin.
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host {
			writeError(w, http.StatusForbidden, fmt.Errorf("requests from another site are refused"))
			return
		}
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) today() string { return physio.Today(s.now()) }

// asOf reads the day asked about; absent means today, taken now.
func (s *Server) asOf(r *http.Request) (string, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("asOf"))
	if raw == "" {
		return s.today(), nil
	}
	return physio.ParseDate(raw)
}

type stateResponse struct {
	Today      string                    `json:"today"`
	DataFile   string                    `json:"dataFile"`
	Settings   physio.Settings           `json:"settings"`
	Patients   []physio.PatientSummary   `json:"patients"`
	Therapists []physio.TherapistSummary `json:"therapists"`
	Entries    int                       `json:"entries"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{Today: s.today(), DataFile: s.store.Path()}
	s.store.Read(func(l *physio.Log) {
		out.Settings, out.Patients, out.Therapists, out.Entries = l.Settings, l.Patients(out.Today), l.Therapists(), len(l.Entries)
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAlerts(w http.ResponseWriter, r *http.Request) {
	asOf, err := s.asOf(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out physio.Board
	s.store.Read(func(l *physio.Log) { out = l.Alerts(asOf) })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePatient(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.URL.Query().Get("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("choose a patient"))
		return
	}
	asOf, err := s.asOf(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out physio.Record
	s.store.Read(func(l *physio.Log) { out, err = l.PatientRecord(id, asOf) })
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleUtilisation(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var out physio.Utilisation
	var err error
	s.store.Read(func(l *physio.Log) {
		out, err = l.Utilisation(strings.TrimSpace(q.Get("from")), strings.TrimSpace(q.Get("to")))
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handleBackup sends the whole log. The file name carries the date only:
// never a patient's name.
func (s *Server) handleBackup(w http.ResponseWriter, r *http.Request) {
	var raw []byte
	var err error
	s.store.Read(func(l *physio.Log) { raw, err = json.MarshalIndent(l, "", "  ") })
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="physio-clinic-backup-`+s.today()+`.json"`)
	_, _ = w.Write(raw)
}

// entryRequest carries money as typed text, so no amount ever passes
// through a binary float on its way to minor units.
type entryRequest struct {
	Entry  physio.Entry `json:"entry"`
	Price  string       `json:"price"`
	Amount string       `json:"amount"`
}

type changeView struct {
	physio.CoverageChange
	Patient string `json:"patient"`
	From    string `json:"from"`
	To      string `json:"to"`
}

type entryResponse struct {
	Entry   physio.Entry   `json:"entry"`
	Changes []changeView   `json:"changes"`
	Wallet  *physio.Wallet `json:"wallet,omitempty"`
	Saved   bool           `json:"saved"`
}

func (s *Server) readEntry(r *http.Request) (physio.Entry, error) {
	var in entryRequest
	if err := decodeBody(r, &in); err != nil {
		return physio.Entry{}, err
	}
	e := in.Entry
	if e.Kind == physio.KindPackage && e.Package != nil {
		minor, err := physio.ParseMoney(in.Price)
		if err != nil {
			return e, fmt.Errorf("price: %w", err)
		}
		e.Package.PriceMinor = minor
	}
	if e.Kind == physio.KindVisit && e.Visit != nil && e.Visit.PayAs == physio.PaySeparate {
		minor, err := physio.ParseMoney(in.Amount)
		if err != nil {
			return e, fmt.Errorf("amount paid: %w", err)
		}
		e.Visit.AmountMinor = minor
	}
	return e, nil
}

func (s *Server) handleEntry(w http.ResponseWriter, r *http.Request) { s.entry(w, r, true) }

func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) { s.entry(w, r, false) }

func (s *Server) entry(w http.ResponseWriter, r *http.Request, keep bool) {
	e, err := s.readEntry(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	now := s.now()
	var got physio.Entry
	var changes []physio.CoverageChange
	if keep {
		got, changes, err = s.store.Append(e, now)
	} else {
		got, changes, err = s.store.Try(e, now)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := entryResponse{Entry: got, Changes: []changeView{}, Saved: keep}
	s.store.Read(func(l *physio.Log) {
		name := func(pid int) string {
			for _, p := range l.Patients(physio.Today(now)) {
				if p.ID == pid {
					return p.Name
				}
			}
			return fmt.Sprintf("patient #%d", pid)
		}
		pkg := func(id int) string {
			switch {
			case id == 0:
				return "not covered by any package"
			case id <= len(l.Entries) && l.Entries[id-1].Package != nil:
				return fmt.Sprintf("package #%d %s", id, l.Entries[id-1].Package.Name)
			}
			return fmt.Sprintf("package #%d", id)
		}
		for _, c := range changes {
			out.Changes = append(out.Changes, changeView{CoverageChange: c, Patient: name(c.PatientID), From: pkg(c.FromPackage), To: pkg(c.ToPackage)})
		}
		if keep && got.Kind == physio.KindVisit {
			wallet := l.Wallet(got.Visit.PatientID, physio.Today(now))
			out.Wallet = &wallet
		}
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var in physio.Settings
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	in.Clinic = strings.TrimSpace(in.Clinic)
	if err := s.store.PutSettings(in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
