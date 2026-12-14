package client

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/syself/hrobot-go/models"
)

const (
	// DefaultBaseURL is the address of the Hetzner Robot webservice.
	DefaultBaseURL string = "https://robot-ws.your-server.de"

	baseURL   = DefaultBaseURL
	version   = "0.3.0"
	userAgent = "hrobot-client/" + version
)

type Client struct {
	Username   string
	Password   string
	baseURL    string
	userAgent  string
	httpClient *http.Client
	timeout    time.Duration
}

// Option changes a setting of a Client. Pass options to NewClient.
type Option func(*Client)

// WithBaseURL sets the address of the webservice. The default is DefaultBaseURL.
// Tests and simulators use it to send the calls to another server.
func WithBaseURL(baseURL string) Option {
	return func(c *Client) {
		c.baseURL = strings.TrimSuffix(baseURL, "/")
	}
}

// WithHTTPClient sets the HTTP client that sends the requests. The default is a new
// http.Client without a time limit. A nil client keeps the default.
func WithHTTPClient(httpClient *http.Client) Option {
	return func(c *Client) {
		if httpClient != nil {
			c.httpClient = httpClient
		}
	}
}

// WithTimeout sets the time limit of one call, from sending the request to reading the whole
// answer. When the limit is reached, the call returns context.DeadlineExceeded.
// Zero, the default, means no limit apart from the context of the call and the HTTP client.
func WithTimeout(timeout time.Duration) Option {
	return func(c *Client) {
		c.timeout = timeout
	}
}

// WithUserAgent sets the User-Agent header of each request.
func WithUserAgent(userAgent string) Option {
	return func(c *Client) {
		c.userAgent = userAgent
	}
}

// NewClient returns a client that logs in with username and password.
// Each client has its own settings, so several clients with different logins,
// addresses and HTTP clients can be used in one program at the same time.
func NewClient(username, password string, opts ...Option) RobotClient {
	c := &Client{
		Username:   username,
		Password:   password,
		baseURL:    baseURL,
		userAgent:  userAgent,
		httpClient: &http.Client{},
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// NewBasicAuthClient returns a client with the default settings.
// It is the same as NewClient(username, password).
func NewBasicAuthClient(username, password string) RobotClient {
	return NewClient(username, password)
}

// NewBasicAuthClientWithCustomHttpClient returns a client that sends its requests with httpClient.
// It is the same as NewClient(username, password, WithHTTPClient(httpClient)).
func NewBasicAuthClientWithCustomHttpClient(username, password string, httpClient *http.Client) RobotClient {
	return NewClient(username, password, WithHTTPClient(httpClient))
}

func (c *Client) SetBaseURL(baseURL string) {
	c.baseURL = baseURL
}

func (c *Client) SetUserAgent(userAgent string) {
	c.userAgent = userAgent
}

func (c *Client) GetVersion() string {
	return version
}

func (c *Client) ValidateCredentials(ctx context.Context) error {
	if _, err := c.doGetRequest(ctx, c.baseURL); err != nil {
		return err
	}
	return nil
}

func (c *Client) SetCredentials(username, password string) error {
	if username == "" {
		return fmt.Errorf("username cannot be empty")
	}
	if password == "" {
		return fmt.Errorf("password cannot be empty")
	}
	c.Username = username
	c.Password = password
	return nil
}

func (c *Client) doGetRequest(ctx context.Context, url string) ([]byte, error) {
	return c.doRequest(ctx, http.MethodGet, url, nil)
}

func (c *Client) doDeleteRequest(ctx context.Context, url string) ([]byte, error) {
	return c.doRequest(ctx, http.MethodDelete, url, nil)
}

func (c *Client) doPostFormRequest(ctx context.Context, url string, formData url.Values) ([]byte, error) {
	return c.doRequest(ctx, http.MethodPost, url, formData)
}

// doRequest sends one request and reads the whole answer. The request stops when ctx ends or
// when the time limit of the client is reached. formData is sent as the body if it is not nil.
func (c *Client) doRequest(ctx context.Context, method, url string, formData url.Values) ([]byte, error) {
	if ctx == nil {
		return nil, fmt.Errorf("context must not be nil")
	}
	if c.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.timeout)
		defer cancel()
	}

	var body io.Reader
	if formData != nil || method == http.MethodPost {
		body = strings.NewReader(formData.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.Header.Set("User-Agent", c.userAgent)
	req.SetBasicAuth(c.Username, c.Password)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, fmt.Errorf("%s %s: %w", method, req.URL.Path, ctxErr)
		}
		return nil, err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, fmt.Errorf("%s %s: %w", method, req.URL.Path, ctxErr)
		}
		return nil, err
	}
	if resp.StatusCode >= 400 && resp.StatusCode <= 599 {
		return nil, errorFromResponse(resp, respBody)
	}
	return respBody, nil
}

func errorFromResponse(resp *http.Response, body []byte) (reterr error) {
	var errorResponse models.ErrorResponse
	reterr = fmt.Errorf("server responded with status code %v", resp.StatusCode)
	if err := json.Unmarshal(body, &errorResponse); err != nil {
		return
	}
	if errorResponse.Error.Code == "" && errorResponse.Error.Message == "" {
		return
	}
	return errorResponse.Error
}
