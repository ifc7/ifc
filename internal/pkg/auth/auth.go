package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/ifc7/ifc/internal"
	"github.com/ifc7/ifc/internal/httpx"
	"github.com/ifc7/ifc/internal/pkg/httperr"
	"github.com/ifc7/ifc/internal/ui"
)

//go:generate oapi-codegen --config=oapi.config.yaml ../../../interfaces/device_auth/device_auth.yaml

// Credentials represents the JWT credentials used to access the IFC API.
type Credentials struct {
	AccessToken  string    `json:"access_token"`
	ExpiresAt    time.Time `json:"expires_at"`
	RefreshToken *string   `json:"refresh_token,omitempty"`
}

// CredentialsService manages getting and refreshing JWT credentials.
type CredentialsService struct {
	*ClientWithResponses
	Credentials        *Credentials
	credentialStore    *FileCredentialStore
	deviceFlowHost     string
	deviceFlowClientId string
	cognitoHost        string
}

// CredentialsServiceOptions are functional options that can be used to configure a CredentialsService.
type CredentialsServiceOptions func(*CredentialsService) error

// WithCredentialStore sets the credential store (for tests).
func WithCredentialStore(store *FileCredentialStore) CredentialsServiceOptions {
	return func(s *CredentialsService) error {
		s.credentialStore = store
		return nil
	}
}

// NewCredentialsService creates a new CredentialsService with the given options.
func NewCredentialsService(opts ...CredentialsServiceOptions) (*CredentialsService, error) {
	client := CredentialsService{
		deviceFlowHost:     internal.DeviceFlowURL,
		deviceFlowClientId: internal.DeviceFlowClientId,
		cognitoHost:        internal.CognitoDomain,
	}
	for _, o := range opts {
		if err := o(&client); err != nil {
			return nil, err
		}
	}
	if client.credentialStore == nil {
		store, err := NewFileCredentialStore()
		if err != nil {
			return nil, err
		}
		client.credentialStore = store
	}
	var clientOpts []ClientOption
	clientOpts = append(clientOpts, WithHTTPClient(httpx.NewClient()), WithRequestEditorFn(client.clientHeaderEditor()))
	clientWithResponses, err := NewClientWithResponses(client.deviceFlowHost, clientOpts...)
	if err != nil {
		return nil, err
	}
	client.ClientWithResponses = clientWithResponses
	return &client, nil
}

// ReadCredentials reads API credentials stored locally.
func (s *CredentialsService) ReadCredentials() error {
	credentials, err := s.credentialStore.Read()
	if err != nil {
		return err
	}
	s.Credentials = credentials
	return nil
}

// WriteCredentials writes API credentials to file locally.
func (s *CredentialsService) WriteCredentials() error {
	return s.credentialStore.Write(s.Credentials)
}

// Login performs the full device flow: request codes, prompt user, poll for tokens.
func (s *CredentialsService) Login(ctx context.Context) error {
	codes, err := s.requestDeviceCodes(ctx)
	if err != nil {
		return err
	}
	if codes.VerificationUriComplete == nil {
		return fmt.Errorf("no verification uri present")
	}

	w := os.Stderr // for a person to act on; stdout is for results
	_, _ = fmt.Fprintf(w, "\n%s\n%s\n%s\n\n%s %s\n\n",
		ui.ScreenTitleTo(w, "Login"),
		ui.ApplyTo(w, ui.Label, "Open this URL in your browser:"),
		ui.ApplyTo(w, ui.Primary, *codes.VerificationUriComplete),
		ui.ApplyTo(w, ui.Label, "Code:"), ui.ApplyTo(w, ui.Emphasis, codes.UserCode))

	stopSpinner := ui.StartSpinner("Waiting for authorization...")
	tokens, err := s.pollForTokens(ctx, codes.DeviceCode, codes.Interval)
	stopSpinner()
	if err != nil {
		return err
	}
	s.setCredentials(tokens)
	err = s.WriteCredentials()
	if err != nil {
		return err
	}
	return nil
}

// ErrLoginRequired means the saved login cannot be used and the user must run ifc
// login again (or set IFC_TOKEN).
var ErrLoginRequired = errors.New("login required")

// RefreshError is a token refresh the identity provider refused. It wraps an
// httperr.StatusError, and ErrLoginRequired when the refresh token itself was
// rejected (HTTP 400, 401 or 403; OAuth 2 answers an expired or revoked token
// with 400 invalid_grant).
type RefreshError struct {
	msg        string
	StatusCode int
}

func (e *RefreshError) Error() string { return e.msg }

func (e *RefreshError) Unwrap() []error {
	errs := []error{httperr.Status(e.StatusCode)}
	switch e.StatusCode {
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden:
		errs = append(errs, ErrLoginRequired)
	}
	return errs
}

// RefreshTokens exchanges a refresh token for new access tokens via Cognito.
func (s *CredentialsService) RefreshTokens(ctx context.Context) error {
	if s.Credentials == nil {
		return fmt.Errorf("credentials not set: %w", ErrLoginRequired)
	}
	if s.Credentials.RefreshToken == nil {
		return fmt.Errorf("no refresh token present: %w", ErrLoginRequired)
	}
	refreshClient, err := NewClientWithResponses(s.cognitoHost, WithHTTPClient(httpx.NewClient()), WithRequestEditorFn(s.clientHeaderEditor()))
	if err != nil {
		return fmt.Errorf("creating refresh client: %w", err)
	}
	response, err := refreshClient.PostOAuth2TokenRefreshWithFormdataBodyWithResponse(ctx, PostOAuth2TokenRefreshFormdataRequestBody{
		ClientId:     s.deviceFlowClientId,
		GrantType:    RefreshToken,
		RefreshToken: *s.Credentials.RefreshToken,
	})
	if err != nil {
		return err
	}
	if response.StatusCode() != http.StatusOK {
		status := fmt.Sprintf("token refresh request failed (status %d)", response.StatusCode())
		if response.JSONDefault != nil {
			if response.JSONDefault.Error != nil {
				status += fmt.Sprintf(", error=%s", *response.JSONDefault.Error)
			}
			if response.JSONDefault.ErrorDescription != nil {
				status += fmt.Sprintf(", description=%s", *response.JSONDefault.ErrorDescription)
			}
		}
		return &RefreshError{msg: fmt.Sprintf("%s: %s", status, response.Body), StatusCode: response.StatusCode()}
	}

	tokenResponse := AccessTokenResponse{}
	err = json.Unmarshal(response.Body, &tokenResponse)
	if err != nil {
		return fmt.Errorf("parse device auth response: %w", err)
	}
	s.setCredentials(&tokenResponse)
	err = s.WriteCredentials()
	if err != nil {
		return err
	}
	return nil
}

// requestDeviceCodes requests device and user codes from the device flow token endpoint.
// Sends client_id in both query string and body: ALB may only forward one or the other to Lambda.
//
// We build url-encoded form explicitly: the oapi-codegen PostTokenFormdataRequestBody uses an unexported
// union field so runtime.MarshalForm skips it and would send an empty body.
func (s *CredentialsService) requestDeviceCodes(ctx context.Context) (*DeviceAuthorizationResponse, error) {
	form := url.Values{}
	form.Set("client_id", s.deviceFlowClientId)
	response, err := s.PostTokenWithBodyWithResponse(ctx,
		&PostTokenParams{
			ClientId:   &s.deviceFlowClientId,
			DeviceCode: nil,
			GrantType:  nil,
		},
		"application/x-www-form-urlencoded",
		strings.NewReader(form.Encode()),
	)
	if err != nil {
		return nil, fmt.Errorf("device flow request: %w", err)
	}
	if response.StatusCode() != http.StatusOK {
		status := fmt.Sprintf("device flow request failed (status %d)", response.StatusCode())
		if response.JSON4XX != nil {
			if response.JSON4XX.Error != nil {
				status += fmt.Sprintf(", error=%s", *response.JSON4XX.Error)
			}
			if response.JSON4XX.ErrorDescription != nil {
				status += fmt.Sprintf(", description=%s", *response.JSON4XX.ErrorDescription)
			}
		}
		return nil, fmt.Errorf("%s: %s", status, response.Body)
	}
	deviceAuthResponse := DeviceAuthorizationResponse{}
	err = json.Unmarshal(response.Body, &deviceAuthResponse)
	if err != nil {
		return nil, fmt.Errorf("parse device auth response: %w", err)
	}
	return &deviceAuthResponse, nil
}

// applyDevicePollError maps a device-flow OAuth error to either "sleep and retry" or a fatal error.
func applyDevicePollError(oauthErr *OAuth2ErrorResponse, intervalSec *int) (waitAndRetry bool, err error) {
	if oauthErr == nil || oauthErr.Error == nil || *oauthErr.Error == "" {
		return false, nil
	}
	errMsg := *oauthErr.Error
	if oauthErr.ErrorDescription != nil && *oauthErr.ErrorDescription != "" {
		errMsg = errMsg + ": " + *oauthErr.ErrorDescription
	}
	switch *oauthErr.Error {
	case "authorization_pending":
		return true, nil
	case "slow_down":
		// RFC 8628: increase polling interval by 5 seconds, but cap growth so a burst of
		// slow_down responses (common with a tight server interval) does not stall login.
		const maxPollIntervalSec = 15
		*intervalSec += 5
		if *intervalSec > maxPollIntervalSec {
			*intervalSec = maxPollIntervalSec
		}
		return true, nil
	case "expired_token", "invalid_grant":
		return false, fmt.Errorf("device code expired or invalid: %s", errMsg)
	default:
		return false, fmt.Errorf("token request failed: %s", errMsg)
	}
}

// pollForTokens polls the token endpoint until the user authorizes or the device code expires.
// Parameters are duplicated in the query string and form body (see requestDeviceCodes).
func (s *CredentialsService) pollForTokens(ctx context.Context, deviceCode string, interval int) (*AccessTokenResponse, error) {
	intervalSec := interval
	if intervalSec < 1 {
		intervalSec = 2
	}

	for {
		grantType := UrnIetfParamsOauthGrantTypeDeviceCode
		form := url.Values{}
		form.Set("client_id", s.deviceFlowClientId)
		form.Set("device_code", deviceCode)
		form.Set("grant_type", string(UrnIetfParamsOauthGrantTypeDeviceCode))
		response, err := s.PostTokenWithBodyWithResponse(ctx,
			&PostTokenParams{
				ClientId:   &s.deviceFlowClientId,
				DeviceCode: &deviceCode,
				GrantType:  &grantType,
			},
			"application/x-www-form-urlencoded",
			strings.NewReader(form.Encode()),
		)
		if err != nil {
			return nil, fmt.Errorf("poll for tokens: %w", err)
		}
		if response.StatusCode() == http.StatusOK {
			tokenResponse := AccessTokenResponse{}
			err = json.Unmarshal(response.Body, &tokenResponse)
			if err != nil {
				return nil, fmt.Errorf("parse device auth response: %w", err)
			}
			if tokenResponse.AccessToken != "" {
				return &tokenResponse, nil
			}
			var oauthErr OAuth2ErrorResponse
			if json.Unmarshal(response.Body, &oauthErr) == nil {
				wait, oerr := applyDevicePollError(&oauthErr, &intervalSec)
				if oerr != nil {
					return nil, oerr
				}
				if wait {
					select {
					case <-ctx.Done():
						return nil, ctx.Err()
					case <-time.After(time.Duration(intervalSec) * time.Second):
					}
					continue
				}
			}
			return nil, fmt.Errorf("device flow returned no access_token: %s", strings.TrimSpace(string(response.Body)))
		}

		errMsg := string(response.Body)
		if response.JSON4XX != nil {
			wait, oerr := applyDevicePollError(response.JSON4XX, &intervalSec)
			if oerr != nil {
				return nil, oerr
			}
			if wait {
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(time.Duration(intervalSec) * time.Second):
				}
				continue
			}
			return nil, fmt.Errorf("token request failed without specific error (status %d): %s", response.StatusCode(), errMsg)
		}

		// Non-JSON error (e.g. ALB/Lambda 5xx during the AuthZ_code race). Wait once and retry.
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Duration(intervalSec) * time.Second):
		}
	}
}

// setCredentials sets or updates the Credentials in the client from a tokenResponse.
func (s *CredentialsService) setCredentials(tokens *AccessTokenResponse) {
	if s.Credentials == nil {
		s.Credentials = &Credentials{}
	}
	s.Credentials.AccessToken = tokens.AccessToken
	s.Credentials.ExpiresAt = tokens.expiresTime()
	// refresh token is not returned by the refresh endpoint
	if tokens.RefreshToken != nil {
		s.Credentials.RefreshToken = tokens.RefreshToken
	}
}

// clientHeaderEditor returns a RequestEditorFn that injects the necessary headers.
func (s *CredentialsService) clientHeaderEditor() RequestEditorFn {
	return func(ctx context.Context, req *http.Request) error {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return nil
	}
}

// expiresTime returns the time at which the access token expires in a time.Time struct.
func (t *AccessTokenResponse) expiresTime() time.Time {
	return time.Now().Add(time.Duration(t.ExpiresIn) * time.Second)
}
