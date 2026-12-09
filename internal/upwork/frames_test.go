package upwork

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestKeepNewestDropsTheOldestFrameWhenThePageLags(t *testing.T) {
	frames := make(chan []byte, 2)

	for _, frame := range []string{"form", "typing", "2fa prompt"} {
		keepNewest(frames, []byte(frame))
	}

	assert.Equal(t, []byte("typing"), <-frames)
	assert.Equal(t, []byte("2fa prompt"), <-frames)
	assert.Empty(t, frames)
}
