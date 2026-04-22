// Package github provides GitHub App authentication helpers.
package github

import (
	"context"
	"crypto/rsa"
	"fmt"
	"net/http"
	"time"

	gojwt "github.com/golang-jwt/jwt/v5"
	gogithub "github.com/google/go-github/v62/github"
)

// AppTransport implements http.RoundTripper and authenticates requests as the
// GitHub App (using a JWT).  It is used to create installation access tokens.
type AppTransport struct {
	appID      int64
	privateKey *rsa.PrivateKey
	base       http.RoundTripper
}

// NewAppTransport creates a new AppTransport.
// privateKeyPEM is the PEM-encoded RSA private key of the GitHub App.
func NewAppTransport(appID int64, privateKeyPEM []byte) (*AppTransport, error) {
	key, err := gojwt.ParseRSAPrivateKeyFromPEM(privateKeyPEM)
	if err != nil {
		return nil, fmt.Errorf("parsing GitHub App private key: %w", err)
	}
	return &AppTransport{
		appID:      appID,
		privateKey: key,
		base:       http.DefaultTransport,
	}, nil
}

// RoundTrip adds a short-lived JWT to the Authorization header.
func (t *AppTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	now := time.Now()
	claims := gojwt.RegisteredClaims{
		IssuedAt:  gojwt.NewNumericDate(now.Add(-60 * time.Second)),
		ExpiresAt: gojwt.NewNumericDate(now.Add(9 * time.Minute)),
		Issuer:    fmt.Sprintf("%d", t.appID),
	}
	token, err := gojwt.NewWithClaims(gojwt.SigningMethodRS256, claims).
		SignedString(t.privateKey)
	if err != nil {
		return nil, fmt.Errorf("signing JWT: %w", err)
	}

	cloned := req.Clone(req.Context())
	cloned.Header.Set("Authorization", "Bearer "+token)
	cloned.Header.Set("Accept", "application/vnd.github+json")
	return t.base.RoundTrip(cloned)
}

// InstallationClient returns a *gogithub.Client authenticated as the given
// installation (using an installation access token).
func InstallationClient(ctx context.Context, appTransport *AppTransport, installationID int64) (*gogithub.Client, error) {
	appClient := gogithub.NewClient(&http.Client{Transport: appTransport})

	token, _, err := appClient.Apps.CreateInstallationToken(ctx, installationID, nil)
	if err != nil {
		return nil, fmt.Errorf("creating installation access token: %w", err)
	}

	return gogithub.NewClient(nil).WithAuthToken(token.GetToken()), nil
}
