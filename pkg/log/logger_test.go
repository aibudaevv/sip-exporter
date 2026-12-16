package log

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

func restoreLoggerAfterTest(t *testing.T) {
	t.Helper()
	previous := zap.L()
	t.Cleanup(func() { zap.ReplaceGlobals(previous) })
}

func TestVerbosity(t *testing.T) {
	tests := []struct {
		name, input string
		want        zapcore.Level
	}{
		{"debug", "debug", zap.DebugLevel},
		{"info", "info", zap.InfoLevel},
		{"warn", "warn", zap.WarnLevel},
		{"warning", "warning", zap.WarnLevel},
		{"error", "error", zap.ErrorLevel},
		{"uppercase", "WARN", zap.WarnLevel},
		{"mixed case", "DeBuG", zap.DebugLevel},
		{"padded", " warn ", zap.WarnLevel},
		{"unknown", "unknown_level", zap.InfoLevel},
		{"typo", "deubg", zap.InfoLevel},
		{"empty", "", zap.InfoLevel},
		{"whitespace", "   ", zap.InfoLevel},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			restoreLoggerAfterTest(t)

			require.NoError(t, Verbosity(tt.input))
			require.Equal(t, tt.want, zap.L().Level())
			require.Equal(t, tt.want == zap.DebugLevel, zap.L().Core().Enabled(zap.DebugLevel))
		})
	}
}

func TestInfoLevelConstant(t *testing.T) {
	require.Equal(t, "info", InfoLevel)
}

func TestSetHandlerInfoLevel(t *testing.T) {
	restoreLoggerAfterTest(t)
	err := setHandler(zap.InfoLevel)
	require.NoError(t, err)
}

func TestSetHandlerDebugLevel(t *testing.T) {
	restoreLoggerAfterTest(t)
	err := setHandler(zap.DebugLevel)
	require.NoError(t, err)
}

func TestSetHandlerErrorLevel(t *testing.T) {
	restoreLoggerAfterTest(t)
	err := setHandler(zap.ErrorLevel)
	require.NoError(t, err)
}

func TestLoggerAfterVerbositySet(t *testing.T) {
	levels := []string{"error", "warn", "info", "debug"}

	for _, level := range levels {
		t.Run(level, func(t *testing.T) {
			restoreLoggerAfterTest(t)
			err := Verbosity(level)
			require.NoError(t, err)

			zap.L().Info("test message", zap.String("level", level))
			zap.L().Debug("debug message")
			zap.L().Warn("warning message")
			zap.L().Error("error message")
		})
	}
}
