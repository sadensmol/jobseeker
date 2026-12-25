package tests_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/sadensmol/jobseeker/internal/app"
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

const noProfileYet = "No profile yet."

var errBrokenPipe = errors.New("broken pipe")

type brokenIO struct{}

func (brokenIO) Read([]byte) (int, error) {
	return 0, errBrokenPipe
}

func (brokenIO) Write([]byte) (int, error) {
	return 0, errBrokenPipe
}

// ProfileRegressionSuite covers the profile CLI beyond the criteria and votes the owner repeats.
type ProfileRegressionSuite struct {
	tests.Suite
}

func TestProfileRegressionSuite(t *testing.T) {
	suite.Run(t, &ProfileRegressionSuite{})
}

func (s *ProfileRegressionSuite) TestShowWithoutAProfileSaysSo() {
	shown, err := s.Profile("", "show")

	s.Require().NoError(err)
	s.Equal(noProfileYet, strings.TrimSpace(shown))
}

func (s *ProfileRegressionSuite) TestShowRestoresADeletedProfileFile() {
	s.SetNotes(firstNotes)
	path := filepath.Join(s.DataDir, "profile.md")
	s.Require().NoError(os.Remove(path))

	shown, err := s.Profile("", "show")

	s.Require().NoError(err)
	s.Contains(shown, firstNotes)
	restored, err := os.ReadFile(path)
	s.Require().NoError(err)
	s.Contains(string(restored), firstNotes)
}

func (s *ProfileRegressionSuite) TestBrokenInputOrOutputFails() {
	s.SetNotes(firstNotes)

	s.Error(app.ProfileCLI(s.Ctx, app.ProfileCLIData{DataDir: s.DataDir, Args: []string{"show"}, In: brokenIO{}, Out: brokenIO{}}))
	s.Error(app.ProfileCLI(s.Ctx, app.ProfileCLIData{DataDir: s.DataDir, Args: []string{"set-notes", "-"}, In: brokenIO{}, Out: &bytes.Buffer{}}))
	shown, err := s.Profile("", "show")
	s.Require().NoError(err)
	s.Contains(shown, firstNotes)
}

func (s *ProfileRegressionSuite) TestNotesFromAFolderAreRefused() {
	_, err := s.Profile("", "set-notes", s.T().TempDir())

	s.Error(err)
}

func (s *ProfileRegressionSuite) TestUnusableDataFolderIsRefused() {
	file := filepath.Join(s.T().TempDir(), "file")
	s.Require().NoError(os.WriteFile(file, []byte("x"), 0o600))
	s.DataDir = filepath.Join(file, "data")

	_, err := s.Profile("", "show")

	s.Error(err)
}

func (s *ProfileRegressionSuite) TestRepeatedAndEmptyReactionsCountOnce() {
	job := tests.NewJob("repeated", s.At(1, 8, 0))
	bot := s.StartBot(s.BotData())
	s.AddSite(bot, s.Feeds.SetFeed("/votes.xml", digestSiteTitle, job))
	s.KeepAndPick(job)
	s.RunDigest(bot, s.At(1, 11, 0))
	pick := s.PostWith(job.URL)
	s.Agents.AnswerAll(tests.UpdateProfile, tests.ProfileAnswer{ProfileMD: "## My notes\n\n## Learned\n- likes repeats\n"})

	s.Vote(bot, tests.OwnerID, upReaction, pick)
	s.Vote(bot, tests.OwnerID, "+1::skin-tone-2", pick)
	s.Unvote(bot, tests.OwnerID, downReaction, pick)
	s.NoError(bot.ReactionAdded(s.Ctx, nil))
	s.NoError(bot.ReactionRemoved(s.Ctx, nil))
	fresh := tests.NewJob("fresh-repeated", s.At(2, 8, 0))
	s.Feeds.SetFeed("/votes.xml", digestSiteTitle, job, fresh)
	s.KeepAndPick(fresh)
	s.RunDigest(bot, s.At(2, 11, 0))

	var in tests.UpdateInput
	s.Agents.Input(tests.Claude, tests.UpdateProfile, &in)
	s.Require().Len(in.Votes, 1)
	s.Equal(tests.VoteUp, in.Votes[0].Vote)
	s.Equal(job.URL, in.Votes[0].URL)
}
