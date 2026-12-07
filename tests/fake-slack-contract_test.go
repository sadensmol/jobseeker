package tests_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"

	"github.com/slack-go/slack"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sadensmol/jobseeker/tests"
)

// The fake Slack must answer like Slack's Web API, or the tests that use it prove nothing.

func postJSON(t *testing.T, target string, body string) (int, string) {
	t.Helper()

	resp, err := http.Post(target, "application/json; charset=utf-8", bytes.NewBufferString(body))
	require.NoError(t, err)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(raw)
}

func TestFakeSlackAnswersTheWebAPICallsTheBotMakes(t *testing.T) {
	fake := tests.NewFakeSlack()
	defer fake.Close()
	api := slack.New("xoxb-qa", slack.OptionAPIURL(fake.APIURL()))

	auth, err := api.AuthTest()
	require.NoError(t, err)
	assert.Equal(t, "UBOT", auth.UserID)

	block := slack.NewSectionBlock(slack.NewTextBlockObject(slack.MarkdownType, "In a block &lt;b&gt;", false, false), nil, nil)
	channel, ts, err := api.PostMessage(tests.ChannelID, slack.MsgOptionBlocks(block))
	require.NoError(t, err)
	assert.Equal(t, tests.ChannelID, channel)
	require.NoError(t, api.AddReaction("+1", slack.NewRefToMessage(channel, ts)))

	status, answer := postJSON(t, fmt.Sprintf("%schat.postMessage", fake.APIURL()), `{"channel":"CJOBS","text":"From JSON","unfurl_links":false}`)
	assert.Equal(t, http.StatusOK, status)
	assert.Contains(t, answer, `"ok":true`)

	assert.Equal(t, []tests.SlackPost{
		{Channel: tests.ChannelID, TS: ts, Text: "In a block <b>"},
		{Channel: tests.ChannelID, TS: "2.000100", Text: "From JSON"},
	}, fake.Posts())
	assert.Equal(t, []tests.SlackReaction{{Channel: tests.ChannelID, TS: ts, Name: "+1"}}, fake.Reactions())

	_, err = api.GetUserInfo("U1")
	assert.Error(t, err)
	status, _ = postJSON(t, fmt.Sprintf("%schat.postMessage", fake.APIURL()), `{"channel":`)
	assert.Equal(t, http.StatusBadRequest, status)
}

func TestMessageTextFallsBackToTheBlocks(t *testing.T) {
	blocks, err := json.Marshal(map[string]any{"blocks": []any{
		map[string]any{"type": "section", "text": map[string]any{"type": "mrkdwn", "text": "first"}},
		map[string]any{"type": "context", "elements": []any{map[string]any{"type": "mrkdwn", "text": "second &amp; last"}}},
	}})
	require.NoError(t, err)

	assert.Equal(t, "first\nsecond & last", tests.MessageText(blocks))
	assert.Equal(t, "plain", tests.MessageText([]byte(`{"text":"plain","blocks":[{"type":"section"}]}`)))
	assert.Empty(t, tests.MessageText([]byte(`not json`)))
	assert.Empty(t, tests.MessageText([]byte(`{"blocks":"not a list"}`)))
}
