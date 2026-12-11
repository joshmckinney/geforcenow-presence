package steam

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/joshmckinney/geforcenow-presence/internal/titlematch"
)

var client = &http.Client{Timeout: 10 * time.Second}

type SteamSearchResponse struct {
	Total int `json:"total"`
	Items []struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"items"`
}

func FetchSteamArt(gameName string) (string, error) {
	encodedName := url.QueryEscape(gameName)
	searchURL := fmt.Sprintf("https://store.steampowered.com/api/storesearch/?term=%s&l=english&cc=US", encodedName)

	resp, err := client.Get(searchURL)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var result SteamSearchResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil || result.Total == 0 {
		return "", fmt.Errorf("game not found on Steam")
	}

	if len(result.Items) == 0 {
		return "", fmt.Errorf("game not found on Steam")
	}

	candidates := make([]string, len(result.Items))
	for i, item := range result.Items {
		candidates[i] = item.Name
	}

	bestIdx := titlematch.BestMatch(gameName, candidates)
	if bestIdx < 0 {
		return "", fmt.Errorf("no accurate title match on Steam for %q", gameName)
	}

	return fmt.Sprintf("https://cdn.akamai.steamstatic.com/steam/apps/%d/header.jpg", result.Items[bestIdx].ID), nil
}
