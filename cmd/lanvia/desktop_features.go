//go:build desktop

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const lanviaGitHubURL = "https://github.com/chenyuntaot/Lanvia"

type UpdateInfo struct {
	Current   string `json:"current"`
	Latest    string `json:"latest"`
	Available bool   `json:"available"`
	URL       string `json:"url"`
}

func (s *DesktopService) CheckForUpdates(ctx context.Context) (UpdateInfo, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://api.github.com/repos/chenyuntaot/Lanvia/releases/latest", nil)
	if err != nil {
		return UpdateInfo{}, err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "Lanvia/"+clientVersion)
	client := &http.Client{Timeout: 10 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return UpdateInfo{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return UpdateInfo{}, errors.New("无法读取 GitHub 最新版本")
	}
	var release struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
	}
	if err := json.NewDecoder(response.Body).Decode(&release); err != nil {
		return UpdateInfo{}, err
	}
	latest := strings.TrimSpace(release.TagName)
	if latest == "" {
		return UpdateInfo{}, errors.New("GitHub 没有可用的正式版本")
	}
	if release.HTMLURL == "" {
		release.HTMLURL = lanviaGitHubURL + "/releases"
	}
	return UpdateInfo{
		Current: clientVersion, Latest: latest,
		Available: compareVersions(latest, clientVersion) > 0,
		URL:       release.HTMLURL,
	}, nil
}

func compareVersions(left, right string) int {
	leftParts := versionParts(left)
	rightParts := versionParts(right)
	for index := 0; index < len(leftParts) || index < len(rightParts); index++ {
		var leftValue, rightValue int
		if index < len(leftParts) {
			leftValue = leftParts[index]
		}
		if index < len(rightParts) {
			rightValue = rightParts[index]
		}
		if leftValue > rightValue {
			return 1
		}
		if leftValue < rightValue {
			return -1
		}
	}
	return 0
}

func versionParts(value string) []int {
	value = strings.TrimPrefix(strings.TrimSpace(value), "v")
	value = strings.SplitN(value, "-", 2)[0]
	parts := strings.Split(value, ".")
	result := make([]int, 0, len(parts))
	for _, part := range parts {
		number, err := strconv.Atoi(part)
		if err != nil || number < 0 {
			result = append(result, 0)
			continue
		}
		result = append(result, number)
	}
	return result
}

func (s *DesktopService) OpenURL(url string) error {
	if url != lanviaGitHubURL && !strings.HasPrefix(url, lanviaGitHubURL+"/") {
		return errors.New("只允许打开 Lanvia GitHub 页面")
	}
	var command string
	var args []string
	switch runtime.GOOS {
	case "darwin":
		command, args = "open", []string{url}
	case "windows":
		command, args = "rundll32.exe", []string{"url.dll,FileProtocolHandler", url}
	default:
		command, args = "xdg-open", []string{url}
	}
	return exec.Command(command, args...).Start()
}
