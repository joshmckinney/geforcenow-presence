package gog

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/joshmckinney/geforcenow-presence/internal/titlematch"
)

var client = &http.Client{Timeout: 10 * time.Second}

type GOGSearchResponse struct {
	Products []struct {
		Title string `json:"title"`
		Image string `json:"image"`
		URL   string `json:"url"`
	} `json:"products"`
}

// FetchGOGMetadata looks up a game on GOG and returns its artwork URL and GOG Store URL.
func FetchGOGMetadata(gameName string) (imageURL string, storeURL string, err error) {
	encodedName := url.QueryEscape(gameName)
	searchURL := fmt.Sprintf("https://embed.gog.com/games/ajax/filtered?mediaType=game&search=%s", encodedName)

	resp, err := client.Get(searchURL)
	if err != nil {
		return "", "", err
	}
	defer func() { _ = resp.Body.Close() }()

	var result GOGSearchResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil || len(result.Products) == 0 {
		return "", "", fmt.Errorf("game not found on GOG")
	}

	candidates := make([]string, len(result.Products))
	for i, prod := range result.Products {
		candidates[i] = prod.Title
	}

	bestIdx := titlematch.BestMatch(gameName, candidates)
	if bestIdx < 0 {
		return "", "", fmt.Errorf("no accurate title match on GOG for %q", gameName)
	}

	prod := result.Products[bestIdx]
	imageURL = prod.Image
	if strings.HasPrefix(imageURL, "//") {
		imageURL = "https:" + imageURL
	}
	imageURL += "_glx_master_256.jpg"

	if rawURL := strings.TrimSpace(prod.URL); rawURL != "" {
		storeURL = normalizeGOGStoreURL(rawURL)
	}

	return imageURL, storeURL, nil
}

func normalizeGOGStoreURL(rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	if strings.HasPrefix(trimmed, "/") {
		return "https://www.gog.com" + trimmed
	}
	if strings.HasPrefix(trimmed, "https://") || strings.HasPrefix(trimmed, "http://") {
		return trimmed
	}
	return ""
}

// FetchGOGArt returns the GOG artwork URL for the given game.
func FetchGOGArt(gameName string) (string, error) {
	imgURL, _, err := FetchGOGMetadata(gameName)
	return imgURL, err
}
