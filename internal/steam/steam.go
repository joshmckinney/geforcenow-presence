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
var headClient = &http.Client{Timeout: 3 * time.Second}

type SteamSearchResponse struct {
	Total int `json:"total"`
	Items []struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"items"`
}

// FetchSteamMetadata looks up a game on Steam and returns its artwork URL and Steam Store URL.
func FetchSteamMetadata(gameName string) (imageURL string, storeURL string, err error) {
	encodedName := url.QueryEscape(gameName)
	searchURL := fmt.Sprintf("https://store.steampowered.com/api/storesearch/?term=%s&l=english&cc=US", encodedName)

	resp, err := client.Get(searchURL)
	if err != nil {
		return "", "", err
	}
	defer func() { _ = resp.Body.Close() }()

	var result SteamSearchResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil || result.Total == 0 {
		return "", "", fmt.Errorf("game not found on Steam")
	}

	if len(result.Items) == 0 {
		return "", "", fmt.Errorf("game not found on Steam")
	}

	candidates := make([]string, len(result.Items))
	for i, item := range result.Items {
		candidates[i] = item.Name
	}

	bestIdx := titlematch.BestMatch(gameName, candidates)
	if bestIdx < 0 {
		return "", "", fmt.Errorf("no accurate title match on Steam for %q", gameName)
	}

	appID := result.Items[bestIdx].ID
	imageURL = resolveBestArtworkURL(appID)
	storeURL = fmt.Sprintf("https://store.steampowered.com/app/%d/", appID)
	return imageURL, storeURL, nil
}

// resolveBestArtworkURL prefers Steam's crisp box-art library cover (600x900) over the wide
// 460x215 header.jpg so Discord's 1:1 Rich Presence thumbnail isn't aggressively cropped.
func resolveBestArtworkURL(appID int) string {
	return resolveBestArtworkURLWithBase("https://cdn.akamai.steamstatic.com", appID, headClient)
}

func resolveBestArtworkURLWithBase(baseURL string, appID int, hc *http.Client) string {
	boxArt := fmt.Sprintf("%s/steam/apps/%d/library_600x900.jpg", baseURL, appID)
	if resp, err := hc.Head(boxArt); err == nil {
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			return boxArt
		}
	}
	return fmt.Sprintf("%s/steam/apps/%d/header.jpg", baseURL, appID)
}

// FetchSteamArt returns the Steam header artwork URL for the given game.
func FetchSteamArt(gameName string) (string, error) {
	imgURL, _, err := FetchSteamMetadata(gameName)
	return imgURL, err
}
