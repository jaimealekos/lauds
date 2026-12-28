// Resolución de las referencias de portada de Plex (metadata://, upload://,
// media:// y http(s)://) a un fichero local o a una URL.
package images

import (
	"crypto/sha1"
	"encoding/hex"
	"path/filepath"
	"strings"

	"lauds/common/model"
)

// resolveOrigin convierte la referencia de portada del elemento en un origen
// (ruta local o URL). Devuelve false si el elemento no tiene portada o no se
// puede resolver.
func resolveOrigin(item *model.Item, byID map[string]*model.Item, plexDataDir string) (origin, bool) {
	ref, source := posterReference(item, byID)
	if ref == "" {
		return origin{}, false
	}
	if strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://") {
		return origin{ref: ref, src: ref, isURL: true}, true
	}
	if strings.HasPrefix(ref, "media://") {
		rest := strings.TrimPrefix(ref, "media://")
		if rest == "" {
			return origin{}, false
		}
		rest = strings.TrimPrefix(rest, "/")
		path, ok := pathInRoot(plexDataDir, "Media", "localhost", filepath.FromSlash(rest))
		if !ok {
			return origin{}, false
		}
		return origin{ref: ref, src: path}, true
	}
	owner, folder := bundleOwner(source, byID)
	guid := ""
	if owner != nil && owner.Details != nil {
		guid = owner.Details["guid"]
	}
	if folder == "" || guid == "" {
		return origin{}, false
	}
	h := sha1.Sum([]byte(guid))
	digest := hex.EncodeToString(h[:])
	bundleParts := []string{"Metadata", folder, digest[:1], digest[1:] + ".bundle"}

	switch {
	case strings.HasPrefix(ref, "metadata://"):
		kind, name, ok := splitReference(strings.TrimPrefix(ref, "metadata://"))
		if !ok {
			return origin{}, false
		}
		path, ok := pathInRoot(plexDataDir, append(bundleParts, "Contents", "_combined", kind, name)...)
		if !ok {
			return origin{}, false
		}
		return origin{ref: ref, src: path}, true
	case strings.HasPrefix(ref, "upload://"):
		kind, name, ok := splitReference(strings.TrimPrefix(ref, "upload://"))
		if !ok {
			return origin{}, false
		}
		path, ok := pathInRoot(plexDataDir, append(bundleParts, "Uploads", kind, name)...)
		if !ok {
			return origin{}, false
		}
		return origin{ref: ref, src: path}, true
	default:
		return origin{}, false
	}
}

// posterReference devuelve la referencia de portada del elemento y el
// elemento que la aporta (él mismo, o la temporada o la serie de la que la
// hereda), que es el que decide en qué bundle está.
func posterReference(item *model.Item, byID map[string]*model.Item) (string, *model.Item) {
	if item.Images.Poster != "" {
		return item.Images.Poster, item
	}
	switch item.Kind {
	case model.KindSeason:
		if parent := byID[item.ParentID]; parent != nil {
			return parent.Images.Poster, parent
		}
	case model.KindEpisode:
		if parent := byID[item.ParentID]; parent != nil {
			if parent.Images.Poster != "" {
				return parent.Images.Poster, parent
			}
			if grandparent := byID[parent.ParentID]; grandparent != nil {
				return grandparent.Images.Poster, grandparent
			}
		}
	}
	return "", nil
}

func bundleOwner(item *model.Item, byID map[string]*model.Item) (*model.Item, string) {
	// Una temporada o un episodio con metadatos propios (guid local://, p. ej.
	// una carátula elegida a mano) guarda sus imágenes en su propio bundle, no
	// en el de la serie.
	if item.Kind == model.KindSeason || item.Kind == model.KindEpisode {
		if item.Details != nil && strings.HasPrefix(item.Details["guid"], "local://") {
			return item, "TV Shows"
		}
	}
	switch item.Kind {
	case model.KindMovie, model.KindVideo:
		return item, "Movies"
	case model.KindShow:
		return item, "TV Shows"
	case model.KindSeason:
		if parent := byID[item.ParentID]; parent != nil {
			return parent, "TV Shows"
		}
	case model.KindEpisode:
		if parent := byID[item.ParentID]; parent != nil {
			if grandparent := byID[parent.ParentID]; grandparent != nil {
				return grandparent, "TV Shows"
			}
		}
	case model.KindArtist:
		return item, "Artists"
	case model.KindAlbum:
		return item, "Albums"
	case model.KindTrack:
		if parent := byID[item.ParentID]; parent != nil {
			return parent, "Albums"
		}
	}
	return nil, ""
}

func splitReference(rest string) (kind, name string, ok bool) {
	i := strings.IndexByte(rest, '/')
	if i <= 0 || i == len(rest)-1 {
		return "", "", false
	}
	return rest[:i], rest[i+1:], true
}

// pathInRoot une partes bajo root y rechaza cualquier ruta que salga de root o
// contenga un segmento "..".
func pathInRoot(root string, parts ...string) (string, bool) {
	for _, part := range parts {
		for _, seg := range strings.Split(filepath.ToSlash(part), "/") {
			if seg == ".." {
				return "", false
			}
		}
	}
	rootClean := filepath.Clean(root)
	joined := append([]string{rootClean}, parts...)
	path := filepath.Clean(filepath.Join(joined...))
	rel, err := filepath.Rel(rootClean, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return path, true
}
