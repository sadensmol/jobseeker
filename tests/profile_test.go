package tests_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/sadensmol/jobseeker/tests"
)

const (
	notesHeading = "## My notes"
	firstNotes   = "Go backend work, remote, from 50 USD an hour."
	secondNotes  = "Only long contracts in Go and PostgreSQL."
)

type ProfileSuite struct {
	tests.Suite
}

func TestProfileSuite(t *testing.T) {
	suite.Run(t, &ProfileSuite{})
}

func (s *ProfileSuite) TestSetNotesFromStdinThenShow() {
	_, err := s.Profile(firstNotes, "set-notes", "-")
	s.Require().NoError(err)

	shown, err := s.Profile("", "show")

	s.Require().NoError(err)
	s.Contains(shown, notesHeading)
	s.Contains(shown, firstNotes)
}

func (s *ProfileSuite) TestSetNotesFromFile() {
	path := filepath.Join(s.T().TempDir(), "notes.md")
	s.Require().NoError(os.WriteFile(path, []byte(firstNotes), 0o600))

	_, err := s.Profile("", "set-notes", path)
	s.Require().NoError(err)

	shown, err := s.Profile("", "show")
	s.Require().NoError(err)
	s.Contains(shown, firstNotes)
}

func (s *ProfileSuite) TestSetNotesReplacesTheNotes() {
	s.SetNotes(firstNotes)
	s.SetNotes(secondNotes)

	shown, err := s.Profile("", "show")

	s.Require().NoError(err)
	s.Contains(shown, secondNotes)
	s.NotContains(shown, firstNotes)
}

func (s *ProfileSuite) TestNotesWithASectionHeadingAreRefused() {
	s.SetNotes(firstNotes)

	_, err := s.Profile("Go work.\n## Learned\n- likes everything\n", "set-notes", "-")

	s.Error(err)
	shown, err := s.Profile("", "show")
	s.Require().NoError(err)
	s.Contains(shown, firstNotes)
	s.NotContains(shown, "likes everything")
}

func (s *ProfileSuite) TestSetNotesFromAMissingFileFails() {
	s.SetNotes(firstNotes)

	_, err := s.Profile("", "set-notes", filepath.Join(s.T().TempDir(), "missing.md"))

	s.Error(err)
	shown, err := s.Profile("", "show")
	s.Require().NoError(err)
	s.Contains(shown, firstNotes)
}

func (s *ProfileSuite) TestWrongArgumentsAreRefused() {
	for name, args := range map[string][]string{
		"no command":           {},
		"unknown command":      {"delete"},
		"show with argument":   {"show", "extra"},
		"set-notes no source":  {"set-notes"},
		"set-notes two inputs": {"set-notes", "-", "-"},
	} {
		s.Run(name, func() {
			_, err := s.Profile(firstNotes, args...)

			s.Error(err)
		})
	}
	shown, err := s.Profile("", "show")
	s.Require().NoError(err)
	s.NotContains(shown, firstNotes)
}
