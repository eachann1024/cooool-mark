package theme

import (
	"embed"
	"io/fs"
	"log"

	"github.com/egoist/mygo/ui"
)

//go:embed fonts/*.ttf
var embeddedFonts embed.FS

// RegisterFonts registers the bundled Google Sans Flex static weight instances
// with the UI text engine so Latin copy renders consistently without requiring
// the user to install the font.
func RegisterFonts() {
	entries, err := fs.ReadDir(embeddedFonts, "fonts")
	if err != nil {
		log.Printf("theme: read embedded fonts: %v", err)
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		data, err := embeddedFonts.ReadFile("fonts/" + name)
		if err != nil {
			log.Printf("theme: read embedded font %s: %v", name, err)
			continue
		}
		if err := ui.RegisterFont(data, "Google Sans Flex"); err != nil {
			log.Printf("theme: register font %s: %v", name, err)
		}
	}
}
