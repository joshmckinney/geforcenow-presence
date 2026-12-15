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
	} `json:"products"`
}

func FetchGOGArt(gameName string) (string, error) {
	encodedName := url.QueryEscape(gameName)
	searchURL := fmt.Sprintf("https://embed.gog.com/games/ajax/filtered?mediaType=game&search=%s", encodedName)

	resp, err := client.Get(searchURL)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()

	var result GOGSearchResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil || len(result.Products) == 0 {
		return "", fmt.Errorf("game not found on GOG")
	}

	candidates := make([]string, len(result.Products))
	for i, prod := range result.Products {
		candidates[i] = prod.Title
	}

	bestIdx := titlematch.BestMatch(gameName, candidates)
	if bestIdx < 0 {
		return "", fmt.Errorf("no accurate title match on GOG for %q", gameName)
	}

	imageURL := result.Products[bestIdx].Image
	if strings.HasPrefix(imageURL, "//") {
		imageURL = "https:" + imageURL
	}
	return imageURL + "_glx_master_256.jpg", nil
}
