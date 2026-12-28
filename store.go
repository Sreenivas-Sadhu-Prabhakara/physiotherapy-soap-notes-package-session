package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/physiotherapy-soap-notes-package-session/internal/physio"
)

// Store keeps the clinic log in memory and on disk in one plain JSON file.
// Writes go to a temporary file in the same directory and are then renamed
// over the old one, so a crash or a full disk leaves the previous good file
// intact. Memory changes only after the file is saved.
type Store struct {
	mu   sync.RWMutex
	path string
	log  *physio.Log
}

// OpenStore loads the data file, or starts an empty log if there is none yet.
// An empty, cut-off or inconsistent file is refused, never opened as empty.
func OpenStore(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("data file %s: %w", path, err)
	}
	s := &Store{path: absolute, log: physio.New()}
	raw, err := os.ReadFile(absolute)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the data file %s: %w", absolute, err)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("the data file %s is empty: put your backup copy in its place, or move the file away to start a new clinic record", absolute)
	}
	loaded := &physio.Log{}
	if err := json.Unmarshal(raw, loaded); err != nil {
		return nil, fmt.Errorf("the data file %s is damaged or cut off (%v): put your backup copy in its place", absolute, err)
	}
	if loaded.Entries == nil { // the tool always writes "entries": [], so a missing list is a lost record
		return nil, fmt.Errorf("the data file %s has no list of entries: put your backup copy in its place", absolute)
	}
	if err := loaded.Check(); err != nil {
		return nil, fmt.Errorf("the data file %s does not hold up: %w; put your backup copy in its place", absolute, err)
	}
	s.log = loaded
	return s, nil
}

func (s *Store) Path() string { return s.path }

// Read runs fn against the log under a read lock. fn must not change it.
func (s *Store) Read(fn func(l *physio.Log)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.log)
}

// Try appends an entry to a copy and reports what it would change, keeping
// nothing. Used to show a correction's effect before it is made.
func (s *Store) Try(e physio.Entry, now time.Time) (physio.Entry, []physio.CoverageChange, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	next := s.log.Clone()
	got, err := next.Append(e, now)
	if err != nil {
		return physio.Entry{}, nil, err
	}
	return got, physio.CoverageChanges(s.log, next, physio.Today(now)), nil
}

// Append adds an entry, saves, and only then makes it part of the log.
func (s *Store) Append(e physio.Entry, now time.Time) (physio.Entry, []physio.CoverageChange, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.log.Clone()
	got, err := next.Append(e, now)
	if err != nil {
		return physio.Entry{}, nil, err
	}
	if err := s.save(next); err != nil {
		return physio.Entry{}, nil, err
	}
	changes := physio.CoverageChanges(s.log, next, physio.Today(now))
	s.log = next
	return got, changes, nil
}

func (s *Store) PutSettings(settings physio.Settings) error {
	if err := settings.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.log.Clone()
	next.Settings = settings
	if err := s.save(next); err != nil {
		return err
	}
	s.log = next
	return nil
}

// save writes the data file atomically, readable by its owner only: it holds
// patients' health records.
func (s *Store) save(l *physio.Log) error {
	raw, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return fmt.Errorf("could not encode the record: %w", err)
	}
	raw = append(raw, '\n')
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("could not create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(s.path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("could not write beside %s: %w", s.path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // harmless once the rename has happened
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("could not set permissions on %s: %w", tmpName, err)
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("could not write %s: %w", tmpName, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("could not flush %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("could not close %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("could not replace %s: %w", s.path, err)
	}
	return nil
}
