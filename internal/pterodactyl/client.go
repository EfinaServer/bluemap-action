package pterodactyl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// Client interacts with the Pterodactyl panel client API.
type Client struct {
	PanelURL string
	APIKey   string
	HTTP     *http.Client
}

// NewClient creates a new Pterodactyl API client.
func NewClient(panelURL, apiKey string) *Client {
	return &Client{
		PanelURL: strings.TrimRight(panelURL, "/"),
		APIKey:   apiKey,
		HTTP:     &http.Client{Timeout: 30 * time.Second},
	}
}

// Backup represents a single backup entry from the Pterodactyl API.
type Backup struct {
	UUID         string     `json:"uuid"`
	Name         string     `json:"name"`
	IsSuccessful bool       `json:"is_successful"`
	IsLocked     bool       `json:"is_locked"`
	Bytes        int64      `json:"bytes"`
	CreatedAt    time.Time  `json:"created_at"`
	CompletedAt  *time.Time `json:"completed_at"`
}

type backupListResponse struct {
	Meta struct {
		Pagination *struct {
			Current int `json:"current_page"`
			Total   int `json:"total_pages"`
		} `json:"pagination"`
	} `json:"meta"`
	Object string `json:"object"`
	Data   []struct {
		Object     string `json:"object"`
		Attributes Backup `json:"attributes"`
	} `json:"data"`
}

type downloadResponse struct {
	Object     string `json:"object"`
	Attributes struct {
		URL string `json:"url"`
	} `json:"attributes"`
}

func (c *Client) doRequest(ctx context.Context, path string) (body []byte, err error) {
	url := c.PanelURL + path

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, errors.New("invalid panel URL")
	}

	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("panel request: %w", context.DeadlineExceeded)
		}
		return nil, errors.New("panel request failed; check the panel URL and connection")
	}
	defer func() { err = errors.Join(err, resp.Body.Close()) }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Assume the server may echo credentials or a signed download link.
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		detail := strings.TrimSpace(string(snippet))
		if strings.ContainsAny(detail, "?@") || strings.Contains(detail, "://") || c.APIKey != "" && strings.Contains(detail, c.APIKey) {
			detail = "[redacted]"
		}
		return nil, fmt.Errorf("API returned status %d: %q", resp.StatusCode, detail)
	}
	return io.ReadAll(resp.Body)
}

// ListBackups returns all backups for a given server, sorted by creation time
// (newest first).
func (c *Client) ListBackups(ctx context.Context, serverID string) ([]Backup, error) {
	const maxPages = 10000
	endpoint := "/api/client/servers/" + serverID + "/backups"
	var backups []Backup
	pages := 1
	for page := 1; page <= pages; page++ {
		path := endpoint
		if page > 1 {
			path += fmt.Sprintf("?page=%d", page)
		}
		body, err := c.doRequest(ctx, path)
		if err != nil {
			return nil, fmt.Errorf("listing backups on page %d: %w", page, err)
		}
		var result backupListResponse
		if err := json.Unmarshal(body, &result); err != nil {
			return nil, fmt.Errorf("decoding backup list: %w", err)
		}
		if p := result.Meta.Pagination; p != nil {
			if page == 1 {
				pages = p.Total
			}
			if p.Current != page || p.Total != pages || pages < 1 || pages > maxPages {
				return nil, fmt.Errorf("invalid backup pagination on page %d: got page %d of %d", page, p.Current, p.Total)
			}
		} else if page > 1 {
			return nil, fmt.Errorf("missing backup pagination on page %d", page)
		}
		for _, d := range result.Data {
			backups = append(backups, d.Attributes)
		}
	}
	sort.SliceStable(backups, func(i, j int) bool {
		return backups[i].CreatedAt.After(backups[j].CreatedAt)
	})

	return backups, nil
}

// GetLatestBackup returns the most recent successful backup for a server.
func (c *Client) GetLatestBackup(ctx context.Context, serverID string) (*Backup, error) {
	backups, err := c.ListBackups(ctx, serverID)
	if err != nil {
		return nil, err
	}

	for i := range backups {
		if backups[i].IsSuccessful {
			return &backups[i], nil
		}
	}

	return nil, fmt.Errorf("no successful backup found for server %s", serverID)
}

// GetBackupDownloadURL returns a signed download URL for the given backup.
func (c *Client) GetBackupDownloadURL(ctx context.Context, serverID, backupUUID string) (string, error) {
	body, err := c.doRequest(ctx, "/api/client/servers/"+serverID+"/backups/"+backupUUID+"/download")
	if err != nil {
		return "", err
	}

	var result downloadResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return "", fmt.Errorf("decoding download URL response: %w", err)
	}

	if result.Attributes.URL == "" {
		return "", fmt.Errorf("empty download URL returned for backup %s", backupUUID)
	}

	return result.Attributes.URL, nil
}
