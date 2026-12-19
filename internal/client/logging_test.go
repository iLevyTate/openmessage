package client

import (
	"bytes"
	"testing"

	"github.com/rs/zerolog"
)

func TestGMClientLogging(t *testing.T) {
	for _, level := range []zerolog.Level{
		zerolog.TraceLevel, zerolog.DebugLevel, zerolog.InfoLevel, zerolog.WarnLevel,
		zerolog.ErrorLevel, zerolog.FatalLevel, zerolog.PanicLevel, zerolog.NoLevel, zerolog.Disabled,
	} {
		t.Run(level.String(), func(t *testing.T) {
			var buf bytes.Buffer
			logger := zerolog.New(&buf).Level(level)
			restored, err := NewFromSession(&SessionData{AuthDataJSON: []byte("{}")}, logger)
			if err != nil {
				t.Fatal(err)
			}
			for path, cli := range map[string]*Client{"pairing": NewForPairing(logger), "session": restored} {
				t.Run(path, func(t *testing.T) {
					buf.Reset()
					cli.GM.Logger.Trace().Str("response_body", "synthetic").Msg("transport")
					cli.GM.Logger.Debug().Str("response_body", "synthetic").Msg("transport error")
					if buf.Len() != 0 {
						t.Error("libgm emitted a trace or debug record")
					}
					want := level
					if level == zerolog.TraceLevel || level == zerolog.DebugLevel {
						want = zerolog.InfoLevel
					}
					if got := cli.GM.Logger.GetLevel(); got != want {
						t.Errorf("libgm level = %v, want %v", got, want)
					}
					if got := cli.Logger.GetLevel(); got != level {
						t.Errorf("application level = %v, want %v", got, level)
					}
					buf.Reset()
					cli.GM.Logger.Info().Msg("transport status")
					if (buf.Len() > 0) != (level <= zerolog.InfoLevel) {
						t.Error("libgm did not respect the requested info threshold")
					}
				})
			}
		})
	}
}
