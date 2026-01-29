package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	statusUp       = "UP"
	statusDown     = "DOWN"
	defaultTimeout = 5 * time.Second
)

type config struct {
	TargetURL   string        `yaml:"target_url"`
	StatusFile  string        `yaml:"status_file"`
	WebhookUp   webhookConfig `yaml:"webhook_up"`
	WebhookDown webhookConfig `yaml:"webhook_down"`
}

type webhookConfig struct {
	URL  string `yaml:"url"`
	Body string `yaml:"body"`
}

func checkEndpoint(url string, timeout time.Duration) string {
	client := &http.Client{Timeout: timeout}
	resp, err := client.Get(url)
	if err != nil {
		return statusDown
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return statusUp
	}
	return statusDown
}

func readStatus(path string) (string, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", false, nil
		}
		return "", false, err
	}
	status := strings.TrimSpace(string(data))
	if status == "" {
		return "", false, nil
	}
	if status != statusUp && status != statusDown {
		return "", false, nil
	}
	return status, true, nil
}

func writeStatus(path, status string) error {
	return os.WriteFile(path, []byte(status+"\n"), 0o644)
}

func sendWebhook(url string, body string, timeout time.Duration) error {
	client := &http.Client{Timeout: timeout}
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewBufferString(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("webhook status %d", resp.StatusCode)
	}
	return nil
}

func loadConfig(path string) (config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return config{}, err
	}
	var cfg config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return config{}, err
	}
	if cfg.TargetURL == "" {
		return config{}, errors.New("target_url is required")
	}
	if cfg.StatusFile == "" {
		return config{}, errors.New("status_file is required")
	}
	if cfg.WebhookUp.URL == "" {
		return config{}, errors.New("webhook_up.url is required")
	}
	if cfg.WebhookDown.URL == "" {
		return config{}, errors.New("webhook_down.url is required")
	}
	return cfg, nil
}

func main() {
	if len(os.Args) != 2 {
		log.Fatalf("usage: %s <config.yaml>", os.Args[0])
	}
	cfg, err := loadConfig(os.Args[1])
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	prevStatus, hasPrev, err := readStatus(cfg.StatusFile)
	if err != nil {
		log.Fatalf("read status file: %v", err)
	}

	currentStatus := checkEndpoint(cfg.TargetURL, defaultTimeout)

	if err := writeStatus(cfg.StatusFile, currentStatus); err != nil {
		log.Fatalf("write status file: %v", err)
	}

	if hasPrev && prevStatus != currentStatus {
		webhook := cfg.WebhookDown
		if currentStatus == statusUp {
			webhook = cfg.WebhookUp
		}
		if err := sendWebhook(webhook.URL, webhook.Body, defaultTimeout); err != nil {
			log.Fatalf("send webhook: %v", err)
		}
	}

	log.Printf("checked %s: %s", cfg.TargetURL, currentStatus)
}
