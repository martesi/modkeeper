package uiapp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

func doWebCommand(ctx context.Context, client *http.Client, baseURL, name string, input, output any) error {
	requestBody, err := json.Marshal(struct {
		Name  string `json:"name"`
		Input any    `json:"input"`
	}{Name: name, Input: input})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/command", bytes.NewReader(requestBody))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Modkeeper-Request", "1")
	response, err := client.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return webCommandHTTPError{status: response.StatusCode, message: fmt.Sprintf("API request failed (%s): %s", response.Status, strings.TrimSpace(string(body)))}
	}
	result, err := decodeAPIResponse(response.Body)
	if err != nil {
		return err
	}
	if output == nil || len(result) == 0 || string(result) == "null" {
		return nil
	}
	return json.Unmarshal(result, output)
}

type webCommandHTTPError struct {
	status  int
	message string
}

func (e webCommandHTTPError) Error() string   { return e.message }
func (e webCommandHTTPError) HTTPStatus() int { return e.status }
