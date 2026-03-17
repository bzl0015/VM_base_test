package dispatch

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/bzl0015/VM_base_test/runner/pkg/protocol"
)

// Client communicates with a vm-agent running inside a VM.
type Client struct {
	httpClient *http.Client
}

func NewClient() *Client {
	return &Client{
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

// Execute sends a job execution request to the agent.
func (c *Client) Execute(ctx context.Context, agentAddr string, req *protocol.ExecuteRequest) (*protocol.ExecuteResponse, error) {
	var resp protocol.ExecuteResponse
	err := c.post(ctx, agentAddr+"/execute", req, &resp)
	if err != nil {
		return nil, fmt.Errorf("execute request failed: %w", err)
	}
	return &resp, nil
}

// GetJobStatus queries the agent for a job's current state.
func (c *Client) GetJobStatus(ctx context.Context, agentAddr string, jobID string) (*protocol.JobStatusResponse, error) {
	var resp protocol.JobStatusResponse
	err := c.get(ctx, agentAddr+"/jobs/"+jobID, &resp)
	if err != nil {
		return nil, fmt.Errorf("job status request failed: %w", err)
	}
	return &resp, nil
}

// CancelJob sends a cancellation request to the agent.
func (c *Client) CancelJob(ctx context.Context, agentAddr string, jobID string) (*protocol.CancelResponse, error) {
	var resp protocol.CancelResponse
	err := c.post(ctx, agentAddr+"/jobs/"+jobID+"/cancel", nil, &resp)
	if err != nil {
		return nil, fmt.Errorf("cancel request failed: %w", err)
	}
	return &resp, nil
}

// Heartbeat sends a heartbeat check to the agent.
func (c *Client) Heartbeat(ctx context.Context, agentAddr string, req *protocol.HeartbeatRequest) (*protocol.HeartbeatResponse, error) {
	var resp protocol.HeartbeatResponse
	err := c.post(ctx, agentAddr+"/heartbeat", req, &resp)
	if err != nil {
		return nil, fmt.Errorf("heartbeat request failed: %w", err)
	}
	return &resp, nil
}

// Cleanup sends a cleanup request to the agent.
func (c *Client) Cleanup(ctx context.Context, agentAddr string, req *protocol.CleanupRequest) (*protocol.CleanupResponse, error) {
	var resp protocol.CleanupResponse
	err := c.post(ctx, agentAddr+"/workspace/cleanup", req, &resp)
	if err != nil {
		return nil, fmt.Errorf("cleanup request failed: %w", err)
	}
	return &resp, nil
}

func (c *Client) post(ctx context.Context, url string, body any, result any) error {
	var bodyReader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(data)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bodyReader)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("agent returned %d: %s", resp.StatusCode, string(body))
	}

	return json.NewDecoder(resp.Body).Decode(result)
}

func (c *Client) get(ctx context.Context, url string, result any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("agent returned %d: %s", resp.StatusCode, string(body))
	}

	return json.NewDecoder(resp.Body).Decode(result)
}
