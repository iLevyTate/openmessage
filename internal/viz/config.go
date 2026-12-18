package viz

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// VizConfig holds all configuration for rendering a relationship visualization.
type VizConfig struct {
	// People
	Person1 string // e.g. "Alice"
	Person2 string // e.g. "Bob"

	// Colors (CSS variable values)
	PrimaryColor    string // e.g. "#be123c" (rose)
	SecondaryColor  string // e.g. "#d97706" (amber)
	AccentColor     string // e.g. "#fbbf24"
	BackgroundColor string // e.g. "#0c0a09"

	// Timezone for heatmap display
	Timezone string // e.g. "America/New_York"

	// HashPassword verifier for the optional visual gate. The HTML remains unencrypted.
	PasswordHash string

	// Section ordering (default order used if empty)
	Sections []string

	// Custom narrative content
	Interludes []Interlude // poetic breaks between sections

	// Photo gallery (interspersed between sections chronologically)
	Photos []Photo
}

const (
	passwordIterations = 600_000
	passwordSaltSize   = 16
	passwordAlgorithm  = "pbkdf2-sha256"
)

// HashPassword generates a fresh verifier for each visualization. The browser
// checks this value locally; anyone with the HTML can still read its content.
func HashPassword(password string) (string, error) {
	if password == "" {
		return "", nil
	}

	salt := make([]byte, passwordSaltSize)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key, err := pbkdf2.Key(sha256.New, password, salt, passwordIterations, sha256.Size)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s$%d$%x$%x", passwordAlgorithm, passwordIterations, salt, key), nil
}

type passwordGate struct {
	Salt       string
	Hash       string
	Iterations int
}

// PasswordGate exposes validated parameters to the template. Reject obsolete
// or malformed verifiers instead of producing an unprotected or unusable page.
func (c VizConfig) PasswordGate() (*passwordGate, error) {
	if c.PasswordHash == "" {
		return nil, nil
	}
	parts := strings.Split(c.PasswordHash, "$")
	if len(parts) != 4 || parts[0] != passwordAlgorithm || parts[1] != strconv.Itoa(passwordIterations) ||
		len(parts[2]) != 2*passwordSaltSize || len(parts[3]) != 2*sha256.Size {
		return nil, errors.New("expected a salted PBKDF2-SHA256 verifier")
	}
	if _, err := hex.DecodeString(parts[2] + parts[3]); err != nil {
		return nil, errors.New("invalid password verifier encoding")
	}
	return &passwordGate{Salt: parts[2], Hash: strings.ToLower(parts[3]), Iterations: passwordIterations}, nil
}

// Interlude is a poetic break between data sections.
type Interlude struct {
	Text     string // prose/poetry text
	Position string // section name this interlude appears AFTER
}

// DefaultSections returns the default section ordering.
// Photos are no longer a single section — they are automatically
// interspersed between content sections via distributePhotos().
func DefaultSections() []string {
	return []string{
		"password-gate",
		"hero",
		"timeline-nav",
		"chapter-early",
		"volume-chart",
		"chapter-middle",
		"sender-split",
		"heatmap",
		"chapter-late",
		"phrases",
		"silence",
		"closing",
	}
}
