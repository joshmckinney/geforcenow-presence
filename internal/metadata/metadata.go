package metadata

import (
	"log"

	"github.com/joshmckinney/geforcenow-presence/internal/gog"
	"github.com/joshmckinney/geforcenow-presence/internal/steam"
)

// Resolve returns cached or freshly fetched artwork and store metadata for a game.
// Lookup order: persistent disk cache -> Steam -> GOG -> Discord native app icon -> generic fallback.
func Resolve(gameName string, discordIconURL string) GameMetadata {
	if cached, ok := defaultCache.get(gameName); ok && cached.ImageURL != "" {
		log.Printf("Loaded cached artwork for %s (%s): %s", gameName, cached.Source, cached.ImageURL)
		return cached
	}

	log.Printf("Searching for image metadata for game: %s", gameName)

	if imgURL, storeURL, err := steam.FetchSteamMetadata(gameName); err == nil {
		log.Printf("Found image on Steam: %s", imgURL)
		meta := GameMetadata{
			ImageURL: imgURL,
			StoreURL: storeURL,
			Source:   "steam",
		}
		defaultCache.set(gameName, meta)
		return meta
	} else {
		log.Printf("Warning: Steam search failed: %v", err)
	}

	if imgURL, storeURL, err := gog.FetchGOGMetadata(gameName); err == nil {
		log.Printf("Found image on GOG: %s", imgURL)
		meta := GameMetadata{
			ImageURL: imgURL,
			StoreURL: storeURL,
			Source:   "gog",
		}
		defaultCache.set(gameName, meta)
		return meta
	} else {
		log.Printf("Warning: GOG search failed: %v", err)
	}

	if discordIconURL != "" {
		log.Printf("Using official Discord app icon: %s", discordIconURL)
		meta := GameMetadata{
			ImageURL: discordIconURL,
			Source:   "discord",
		}
		defaultCache.set(gameName, meta)
		return meta
	}

	// Fallback to the generic "geforce_now" asset bundle key on Discord.
	log.Println("Warning: All metadata API searches failed, using generic icon.")
	return GameMetadata{
		ImageURL: "geforce_now",
		Source:   "fallback",
	}
}

// FetchArt tries to find a clear hero/box art image for the given game.
func FetchArt(gameName string) string {
	return Resolve(gameName, "").ImageURL
}
