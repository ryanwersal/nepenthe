package consent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/muesli/cancelreader"
	"golang.org/x/term"

	"github.com/ryanwersal/nepenthe/internal/config"
)

var categoryLabels = map[string]string{
	"dev-caches": "Xcode / Apple Developer caches",
	"containers": "Docker containers and images",
}

func CheckCategoryConsent(ctx context.Context, category string, cfg config.Config, w io.Writer) (bool, error) {
	label, needsConsent := categoryLabels[category]
	if !needsConsent {
		return true, nil
	}
	if answer, ok := cfg.Consent.Categories[category]; ok {
		return answer, nil
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return false, nil
	}
	return prompt(category, label, w, func() (byte, error) { return readKey(ctx) })
}

func readKey(ctx context.Context) (byte, error) {
	fd := int(os.Stdin.Fd())
	oldState, err := term.MakeRaw(fd)
	if err != nil {
		return 0, fmt.Errorf("entering raw mode: %w", err)
	}
	var key [1]byte
	readErr := ReadResponse(ctx, os.Stdin, func(r io.Reader) error {
		_, err := io.ReadFull(r, key[:])
		return err
	})
	if err := term.Restore(fd, oldState); err != nil {
		return 0, errors.Join(readErr, fmt.Errorf("restoring terminal: %w", err))
	}
	return key[0], readErr
}

func prompt(category, label string, w io.Writer, read func() (byte, error)) (bool, error) {
	// A previous result in this scan may have prompted since cfg was loaded.
	cfg, err := config.Load()
	if err != nil {
		return false, err
	}
	if answer, ok := cfg.Consent.Categories[category]; ok {
		return answer, nil
	}

	if _, err := fmt.Fprintf(w, "%s: %s\nExclude these paths? [y/N] ", category, label); err != nil {
		return false, fmt.Errorf("writing consent prompt: %w", err)
	}
	key, err := read()
	if err != nil {
		return false, fmt.Errorf("reading consent: %w", err)
	}

	var answer bool
	switch key {
	case 'y', 'Y':
		answer = true
	case 'n', 'N', '\r', '\n':
		answer = false
	default:
		return false, errors.New("consent cancelled")
	}

	if err := config.SaveConsent(category, answer); err != nil {
		return false, fmt.Errorf("saving consent for %s: %w", category, err)
	}
	if answer {
		_, err = fmt.Fprintf(w, "y\n%s enabled.\n", category)
	} else {
		_, err = fmt.Fprintf(w, "n\n%s skipped.\n", category)
	}
	if err != nil {
		return false, fmt.Errorf("writing consent result: %w", err)
	}
	return answer, nil
}

// ReadResponse interrupts a pending terminal or pipe read without closing stdin.
func ReadResponse(ctx context.Context, in io.Reader, read func(io.Reader) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r, err := cancelreader.NewReader(in)
	if err != nil {
		return err
	}
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		r.Cancel()
		close(done)
	})
	err = read(r)
	if !stop() {
		<-done
	}
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	return errors.Join(err, r.Close())
}
