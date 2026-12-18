package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/e14tech/gowx/v2/internal/forecast"
)

const defaultProviderTimeout = 2 * time.Minute

// Request is the location lookup forwarded to a provider.
type Request struct {
	Query  string
	ZIP    string
	City   string
	State  string
	Hourly bool
}

// Provider fetches a forecast for one request.
type Provider interface {
	Fetch(ctx context.Context, req Request) (forecast.Report, error)
}

// ExecProvider invokes a wx-<cc> binary and reads the JSON contract from stdout.
type ExecProvider struct {
	Path    string
	Name    string
	Timeout time.Duration
	// Command, if set, builds the process. Tests use this to inject a helper.
	Command func(ctx context.Context, name string, args ...string) *exec.Cmd
}

func (p *ExecProvider) Fetch(ctx context.Context, req Request) (forecast.Report, error) {
	timeout := p.Timeout
	if timeout <= 0 {
		timeout = defaultProviderTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	args := req.Args()
	var cmd *exec.Cmd
	if p.Command != nil {
		cmd = p.Command(ctx, p.Path, args...)
	} else {
		cmd = exec.CommandContext(ctx, p.Path, args...)
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()

	name := p.Name
	if name == "" {
		name = p.Path
	}

	if ctx.Err() != nil {
		return forecast.Report{}, providerContextError(name, ctx.Err(), stderr.String())
	}

	out := bytes.TrimSpace(stdout.Bytes())
	errText := strings.TrimSpace(stderr.String())

	if err == nil {
		var rep forecast.Report
		if jsonErr := json.Unmarshal(out, &rep); jsonErr != nil {
			return forecast.Report{}, forecast.OpErr(forecast.ErrProviderFailed, "", "",
				fmt.Sprintf("provider %s returned invalid JSON on stdout: %v; stdout: %s; stderr: %s", name, jsonErr, snippet(string(out)), snippet(errText)), jsonErr)
		}
		if info, ok := forecast.ParseErrorJSON(out); ok {
			return forecast.Report{}, &forecast.RemoteError{Info: info}
		}
		return rep, nil
	}

	if info, ok := forecast.ParseErrorJSON(out); ok {
		return forecast.Report{}, &forecast.RemoteError{Info: info}
	}

	exit := err.Error()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		exit = fmt.Sprintf("exit status %d", ee.ExitCode())
	}
	msg := fmt.Sprintf("provider %s failed (%s)", name, exit)
	if errText != "" {
		msg += ": " + errText
	} else if len(out) > 0 {
		msg += "; stdout: " + snippet(string(out))
	} else {
		msg += "; the provider wrote no JSON error on stdout and no message on stderr"
	}
	return forecast.Report{}, forecast.OpErr(forecast.ErrProviderFailed, "", requestInput(req), msg, err)
}

func providerContextError(name string, ctxErr error, stderr string) error {
	msg := fmt.Sprintf("provider %s: %v", name, ctxErr)
	if s := strings.TrimSpace(stderr); s != "" {
		msg += "; stderr: " + s
	}
	return forecast.OpErr(forecast.ErrInternal, "", "", msg, ctxErr)
}

// Args is the argv passed to wx-<cc>. -json is always set so the provider
// speaks the JSON contract. The location query is placed after "--".
func (req Request) Args() []string {
	args := []string{"-json"}
	if req.Hourly {
		args = append(args, "-hourly")
	}
	if req.ZIP != "" {
		args = append(args, "-zip", req.ZIP)
	}
	if req.City != "" {
		args = append(args, "-city", req.City)
	}
	if req.State != "" {
		args = append(args, "-state", req.State)
	}
	if req.Query != "" {
		args = append(args, "--", req.Query)
	}
	return args
}

func requestInput(req Request) string {
	if req.ZIP != "" {
		return req.ZIP
	}
	if req.Query != "" {
		return req.Query
	}
	return forecast.JoinInput(req.City, []string{req.State})
}

func snippet(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 300 {
		return s[:300] + "..."
	}
	return s
}

// stubProvider is a Provider used by interface tests.
type stubProvider struct {
	rep forecast.Report
	err error
	got Request
}

func (s *stubProvider) Fetch(ctx context.Context, req Request) (forecast.Report, error) {
	s.got = req
	if err := ctx.Err(); err != nil {
		return forecast.Report{}, err
	}
	return s.rep, s.err
}
