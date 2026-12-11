package websearch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Use the already-installed Poppler CLI on bytes vetted and bounded by the
// existing fetch path. The helper never receives a URL, path, or credential.
func localPDFText(ctx context.Context, data []byte, pages int) (string, error) {
	bin, err := exec.LookPath("pdftotext")
	if err != nil {
		return "", errors.New("local PDF text extraction requires pdftotext (Poppler)")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-enc", "UTF-8", "-nopgbrk", "-l", strconv.Itoa(min(pages, 1000)), "-", "-")
	cmd.Stdin = bytes.NewReader(data)
	cmd.WaitDelay = time.Second
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	text, readErr := readLimited(out, 4<<20, func() error { return errors.New("extracted PDF text exceeds 4 MiB") })
	if readErr != nil {
		cancel()
	}
	waitErr := cmd.Wait()
	if readErr != nil {
		return "", readErr
	}
	if waitErr != nil {
		return "", fmt.Errorf("local PDF text extraction failed: %w", waitErr)
	}
	result := strings.TrimSpace(string(text))
	if result == "" {
		return "", errors.New("no embedded PDF text found (OCR is not configured)")
	}
	return result, nil
}
