// Package auth resolves the registry credential a publish step needs, from one
// of several sources, behind a single precedence policy. It is the general seam
// every ecosystem shares: the policy (which source wins) lives here, while the
// registry-specific bits (npm's OIDC exchange endpoint, the credentials-file
// format) live in the adapters.
//
// Precedence, first match wins:
//
//  1. OIDC trusted publishing — a CI OIDC identity exchanged for an ephemeral
//     token. (Added in a later slice; the seam is shaped for it now.)
//  2. A configured secret reference — "op://…" (1Password), "env:NAME",
//     "cmd:…" (a shell command whose stdout is the token), or "doppler:NAME"
//     (a secrets manager's release config, via the core/secrets Reader the
//     context carries). Resolved just-in-time so a time-limited secret stays
//     fresh.
//  3. A fallback environment variable (e.g. NPM_TOKEN).
//  4. Nothing — the caller falls back to the package manager's ambient
//     credential (~/.npmrc and friends), i.e. today's behaviour.
//
// A resolved token is registered with the caller's Masker so it never appears
// in logs, and is returned to the caller; the caller hands it to the adapter,
// which renders its own ecosystem-native credentials file.
package auth

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/rigsmith/rigsmith/core/secrets"
)

// Method names the mechanism that produced a credential.
type Method string

const (
	// MethodNone means no credential was resolved; use the ambient one.
	MethodNone Method = "none"
	// MethodEnv means the token came from an environment variable.
	MethodEnv Method = "env"
	// MethodRef means the token came from a secret-manager reference/command.
	MethodRef Method = "secret-ref"
	// MethodOIDC means the token was minted via OIDC trusted publishing.
	MethodOIDC Method = "oidc"
	// MethodManager means the token came from a secrets manager (Doppler).
	MethodManager Method = "secrets-manager"
)

// Credential is a resolved registry credential.
type Credential struct {
	// Token is the bearer token to authenticate the publish. Empty when
	// Method is MethodNone.
	Token string
	// Method records how Token was obtained, for reporting.
	Method Method
	// Provenance asks the adapter to attach a provenance attestation when its
	// toolchain supports it. Only OIDC sets this today.
	Provenance bool
	// Source names where a secrets-manager token came from ("Doppler
	// owlwatch/release"), for reporting. Never the value.
	Source string
}

// Resolved reports whether a usable token was produced.
func (c Credential) Resolved() bool { return c.Token != "" }

// Masker accepts secret values to redact from output. *Redactor implements it;
// so does the pipeline's SecretMasker.
type Masker interface{ Add(string) }

// Request describes how to resolve a credential for one registry.
type Request struct {
	// Ref is a configured secret reference: "op://…", "env:NAME", or "cmd:…".
	// Empty skips the secret-ref step.
	Ref string
	// FallbackEnv is an environment variable read when Ref is empty (e.g.
	// "NPM_TOKEN"). Empty skips the fallback step.
	FallbackEnv string
	// Masker, when set, receives any resolved token so it is redacted.
	Masker Masker
}

// Resolve walks the precedence chain and returns the first credential it finds.
// A MethodNone credential (no error) means "nothing configured — use ambient".
func Resolve(ctx context.Context, req Request) (Credential, error) {
	if ref := strings.TrimSpace(req.Ref); ref != "" {
		if provider, name, ok := secrets.ParseRef(ref); ok {
			return resolveManagerRef(ctx, provider, name, req.Masker)
		}
		token, method, err := resolveRef(ctx, ref)
		if err != nil {
			return Credential{}, err
		}
		if token == "" {
			return Credential{}, fmt.Errorf("auth ref %q %w", ref, ErrEmptyToken)
		}
		mask(req.Masker, token)
		return Credential{Token: token, Method: method}, nil
	}

	if env := strings.TrimSpace(req.FallbackEnv); env != "" {
		if token := strings.TrimSpace(os.Getenv(env)); token != "" {
			mask(req.Masker, token)
			return Credential{Token: token, Method: MethodEnv}, nil
		}
	}

	return Credential{Method: MethodNone}, nil
}

// ErrEmptyToken is a reference that resolved, to nothing (an unset
// environment variable, a command that printed nothing).
var ErrEmptyToken = errors.New("resolved to an empty token")

// SafeReason says why ref couldn't be resolved without anything the
// resolution produced: a failed command's stderr, or 1Password's, can carry a
// secret (a helper that echoes the token it was given, say), so neither is in
// it. A cmd: reference is shown by kind alone, since the command line itself
// may hold one. For a message that outlives the terminal, such as a request
// sent to a plugin, or one printed where the resolver's output isn't wanted.
func SafeReason(ref string, err error) string {
	ref = strings.TrimSpace(ref)
	shown := ref
	switch {
	case strings.HasPrefix(ref, "cmd:"):
		shown = "cmd:…"
	case strings.HasPrefix(ref, "env:"), strings.HasPrefix(ref, "op://"):
	default:
		if _, _, ok := secrets.ParseRef(ref); ok {
			break
		}
		return "the auth ref isn't one of op://…, env:NAME, cmd:… or doppler:NAME"
	}
	if errors.Is(err, ErrEmptyToken) {
		return fmt.Sprintf("auth ref %q %s", shown, ErrEmptyToken)
	}
	return fmt.Sprintf("auth ref %q failed", shown)
}

// resolveRef interprets a secret reference and returns its token plus the method
// that produced it.
func resolveRef(ctx context.Context, ref string) (string, Method, error) {
	switch {
	case strings.HasPrefix(ref, "op://"):
		// 1Password secret reference, resolved via the op CLI (with actionable
		// errors for the missing/signed-out/not-found cases).
		out, err := resolveOpRef(ctx, ref)
		return out, MethodRef, err

	case strings.HasPrefix(ref, "env:"):
		return envRef(ref), MethodEnv, nil

	case strings.HasPrefix(ref, "cmd:"):
		// Arbitrary command whose stdout is the token. Run through the shell so
		// the user can write a pipeline (e.g. "cmd:op item get npm --otp").
		out, err := runToken(ctx, "sh", "-c", strings.TrimPrefix(ref, "cmd:"))
		return out, MethodRef, err

	default:
		return "", MethodNone, fmt.Errorf("unrecognized auth ref %q: want op://…, env:NAME, cmd:…, or doppler:NAME", ref)
	}
}

// envRef reads an "env:NAME" reference: NAME's value, trimmed.
func envRef(ref string) string {
	return strings.TrimSpace(os.Getenv(strings.TrimPrefix(ref, "env:")))
}

// ResolveEnvValue reads a setting that is not a secret but may come from one —
// an account name a workflow keeps in a CI secret, say. "env:NAME" is read from
// the environment as an auth ref's is, and is an error when NAME is unset or
// empty; anything else is the value itself.
func ResolveEnvValue(value string) (string, error) {
	if !strings.HasPrefix(value, "env:") {
		return value, nil
	}
	if v := envRef(value); v != "" {
		return v, nil
	}
	return "", fmt.Errorf("%q: environment variable %s is unset or empty", value, strings.TrimPrefix(value, "env:"))
}

// runToken runs a capture command and returns its trimmed stdout. stderr is
// surfaced on failure but never mixed into the token (a capture command must
// write only the secret to stdout).
func runToken(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var out, errBuf strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("auth command %q failed: %w: %s", name, err, strings.TrimSpace(errBuf.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

// resolveManagerRef reads a "doppler:NAME" reference through the Reader ctx
// carries (shiprig puts one there from .rig.json's release config). With no
// Reader there is nowhere to read from, which is an error, never an empty
// credential.
func resolveManagerRef(ctx context.Context, provider, name string, m Masker) (Credential, error) {
	r := secrets.ReaderFrom(ctx)
	if r == nil {
		return Credential{}, fmt.Errorf("auth ref %s:%s needs a %q block in .rig.json naming the project and its release config", provider, name, provider)
	}
	if got := r.Provider().Name(); got != provider {
		return Credential{}, fmt.Errorf("auth ref %s:%s names %s, but .rig.json configures %s", provider, name, provider, got)
	}
	token, source, err := r.Get(ctx, name)
	if err != nil {
		return Credential{}, err
	}
	mask(m, token)
	return Credential{Token: token, Method: MethodManager, Source: source + " (" + name + ")"}, nil
}

func mask(m Masker, token string) {
	if m != nil {
		m.Add(token)
	}
}
