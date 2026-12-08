package config_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sadensmol/jobseeker/internal/config"
)

func TestLoadRefusesAnUnreadableLoginURLWithoutPrintingIt(t *testing.T) {
	clearLoginPageSettings(t)
	t.Setenv(envLoginURL, "https://tail1234%zz")

	_, err := config.Load()

	require.Error(t, err)
	assert.Contains(t, err.Error(), envLoginURL)
	assert.NotContains(t, err.Error(), boardHostPart)
}
