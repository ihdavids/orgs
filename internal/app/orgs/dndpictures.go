package orgs

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// The pictures a GM shows the table: an images folder beside the map's org
// file, its subfolders (npcs, monsters, players...) the categories. The map
// viewer lists them to search, shows one on its own screen and the players',
// and adds new ones - dropped, pasted, or fetched from a url (a page's own
// picture, as a link preview finds it, when the url is a page).

var showExts = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".gif": true, ".svg": true, ".avif": true}

// The most a picture added may weigh.
const showMaxBytes = 30 << 20

type showPicture struct {
	Path     string `json:"path"`           // relative to the org file: images/npcs/elf.png
	Name     string `json:"name"`           // elf
	Category string `json:"category"`       // npcs, or "" at the top of images
	Size     string `json:"size,omitempty"` // a token's: "large", else small; a tile's squares, "3x2"
	// An animated token's still picture (a picture beside the video with its
	// name), for a thumbnail.
	Still  string `json:"still,omitempty"`
	Shared bool     `json:"shared,omitempty"` // from the shared folder (dndSharedPath)
	Tags   []string `json:"tags,omitempty"`   // the GM's words for it, from the folder's json
}

// Tokens may also be videos: a looping animated token (a WebM with a clear
// background plays as one in a browser).
var videoExts = map[string]bool{".webm": true, ".mp4": true, ".m4v": true}

// The prefix a path in the shared folder is given, in place of a path
// relative to the map's org file: @shared/tokens/goblin.png.
const sharedPrefix = "@shared/"

// The shared folders (dndSharedPath, one or a list), in order: relative to
// the first org directory, ~ for home. Paths in any of them start @shared/,
// and one found in two is the first's.
func sharedDirs() []string {
	if Conf().Server == nil {
		return nil
	}
	out := []string{}
	seen := map[string]bool{}
	for _, p := range Conf().Server.DndSharedPath {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if strings.HasPrefix(p, "~") {
			if home, err := os.UserHomeDir(); err == nil {
				p = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(p, "~"), "/"))
			}
		}
		if !filepath.IsAbs(p) && len(Conf().Server.OrgDirs) > 0 {
			p = filepath.Join(Conf().Server.OrgDirs[0], p)
		}
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		if p = filepath.Clean(p); !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

// The first shared folder, if one is set: where a token made for every map
// goes, and the sound board's and music's folders when they are not set.
func sharedDir() (string, bool) {
	if dirs := sharedDirs(); len(dirs) > 0 {
		return dirs[0], true
	}
	return "", false
}

// walkShow lists one tokens, tiles or images folder: `top` the folder, `as`
// what its paths start with (tokens/, or @shared/tokens/). A video and a
// picture of the same name in one folder are one token: the video, with the
// picture its still.
func walkShow(top, as, folder string, shared bool, cats map[string]bool) []showPicture {
	sizes := readTokenSizes(top)
	tokens := folder != "images" // tokens and tiles may be videos
	type found struct{ rel, name, ext string }
	byDir := map[string][]found{}
	zips := []showPicture{}
	filepath.WalkDir(top, func(p string, e os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if e.IsDir() {
			if strings.HasPrefix(e.Name(), ".") && p != top {
				return filepath.SkipDir
			}
			if rel, err := filepath.Rel(top, p); err == nil && rel != "." && !strings.Contains(rel, string(filepath.Separator)) {
				cats[rel] = true
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		if k, _ := archiveKind(e.Name()); k != "" {
			// An archive is a folder of its own (dndarchive.go).
			rel, _ := filepath.Rel(top, p)
			zips = append(zips, archivePictures(p, filepath.ToSlash(rel), as, folder, sizes, shared, cats)...)
			return nil
		}
		if !showExts[ext] && !(tokens && videoExts[ext]) {
			return nil
		}
		rel, _ := filepath.Rel(top, p)
		rel = filepath.ToSlash(rel)
		byDir[filepath.Dir(rel)] = append(byDir[filepath.Dir(rel)], found{rel, strings.TrimSuffix(e.Name(), filepath.Ext(e.Name())), ext})
		return nil
	})
	out := []showPicture{}
	for _, list := range byDir {
		stills := map[string]string{}
		videos := map[string]bool{}
		for _, f := range list {
			if videoExts[f.ext] {
				videos[f.name] = true
			} else {
				stills[f.name] = f.rel
			}
		}
		for _, f := range list {
			if !videoExts[f.ext] && videos[f.name] {
				continue // the still of a video, listed with it
			}
			cat := ""
			if parts := strings.Split(f.rel, "/"); len(parts) > 1 {
				cat = parts[0]
			}
			pic := showPicture{Path: as + f.rel, Name: f.name, Category: cat, Size: sizes.Sizes[f.rel], Shared: shared, Tags: sizes.Tags[f.rel]}
			if folder == "tiles" {
				pic.Name = tileName(f.name)
				if pic.Size == "" {
					pic.Size = tileSquares(f.name)
				}
			}
			if n := sizes.Names[f.rel]; n != "" {
				pic.Name = n
			}
			if videoExts[f.ext] && stills[f.name] != "" {
				pic.Still = as + stills[f.name]
			}
			out = append(out, pic)
		}
	}
	return append(out, zips...)
}

// resolveShow finds a picture or token by the path the map viewer has for
// it: relative to the map's org file (tokens/x.png), or in the shared folder
// (@shared/tokens/x.png). Answers the file, its folder's top, and whether the
// path is one.
func resolveShow(fname, folder, rel string) (string, string, bool) {
	if strings.Contains(rel, "..") {
		return "", "", false
	}
	if strings.HasPrefix(rel, sharedPrefix) {
		// The first shared folder that has it; with none, the first's
		// (so the caller answers "no picture at").
		first, firstTop := "", ""
		for _, dir := range sharedDirs() {
			top := filepath.Join(dir, folder)
			p := filepath.Clean(filepath.Join(dir, filepath.FromSlash(strings.TrimPrefix(rel, sharedPrefix))))
			in, err := filepath.Rel(top, p)
			if err != nil || in == "." || strings.HasPrefix(in, "..") {
				return "", "", false
			}
			if showExists(p) {
				return p, top, true
			}
			if first == "" {
				first, firstTop = p, top
			}
		}
		if first == "" {
			return "", "", false
		}
		return first, firstTop, true
	}
	return showPath(fname, folder, rel)
}

// showExists says whether a picture is there: the file, or for one inside
// an archive (tokens/Pack.zip/Pack/x.png), the archive.
func showExists(p string) bool {
	if _, err := os.Stat(p); err == nil {
		return true
	}
	if zip, inZip, ok := splitArchive(p); ok && inZip != "" {
		if _, err := os.Stat(zip); err == nil {
			return true
		}
	}
	return false
}

// Which folder beside the map: the pictures to show, the tokens, or the
// tiles (pieces of map put down, turned and sized on it).
func showFolder(f string) (string, bool) {
	switch strings.TrimSpace(f) {
	case "", "images":
		return "images", true
	case "tokens":
		return "tokens", true
	case "tiles":
		return "tiles", true
	}
	return "", false
}

// What a folder knows of its pictures, by path inside it, in a json named
// for the folder (tokens/tokens.json, tiles/tiles.json, images/images.json):
// a token's size (not in it: small), a tile's squares ("3x2"), and the tags
// the GM has given each. A path through an archive is a key like any other,
// so a picture in a zip is sized and tagged without touching the zip.
type tokenSizes struct {
	Sizes map[string]string   `json:"sizes"`
	Tags  map[string][]string `json:"tags,omitempty"`
	// A name the GM gave it, shown in place of its file's: renaming never
	// moves a file, since maps refer to pictures by their paths.
	Names map[string]string `json:"names,omitempty"`
}

func folderMetaFile(dir string) string {
	return filepath.Join(dir, filepath.Base(dir)+".json")
}

func readTokenSizes(dir string) tokenSizes {
	var t tokenSizes
	if b, err := os.ReadFile(folderMetaFile(dir)); err == nil {
		json.Unmarshal(b, &t)
	}
	if t.Sizes == nil {
		t.Sizes = map[string]string{}
	}
	if t.Tags == nil {
		t.Tags = map[string][]string{}
	}
	if t.Names == nil {
		t.Names = map[string]string{}
	}
	return t
}

func writeTokenSizes(dir string, t tokenSizes) error {
	if len(t.Tags) == 0 {
		t.Tags = nil
	}
	if len(t.Names) == 0 {
		t.Names = nil
	}
	b, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	return os.WriteFile(folderMetaFile(dir), b, 0644)
}

// cleanPictureTags is tags as kept: lower case, single spaces, no commas, each once,
// in the order given.
func cleanPictureTags(in []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, t := range in {
		for _, one := range strings.Split(t, ",") {
			one = strings.ToLower(strings.Join(strings.Fields(one), " "))
			if len([]rune(one)) > 40 {
				one = string([]rune(one)[:40])
			}
			if one != "" && !seen[one] {
				seen[one] = true
				out = append(out, one)
			}
		}
	}
	return out
}

// A tile's size in squares in its file's name: Room_Crypt_3x4.
var tileSizeRe = regexp.MustCompile(`(?i)(?:^|[^0-9])(\d{1,2})\s*[x×]\s*(\d{1,2})(?:[^0-9]|$)`)

// A tile's name from its file's: the words, without a size in squares or the
// pack's separators ("Room_Crypt_3x4" is Room Crypt).
func tileName(stem string) string {
	s := tileSizeRe.ReplaceAllString(stem, " ")
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r == '_' || r == ' ' || r == '-' || r == '.' }), " ")
	if s == "" {
		return stem
	}
	return s
}

// A tile's squares when its file's name says (Room_3x4.png: 3 across, 4
// down), else "" (the map viewer works it out from the picture).
func tileSquares(stem string) string {
	m := tileSizeRe.FindStringSubmatch(stem)
	if m == nil || strings.TrimLeft(m[1], "0") == "" || strings.TrimLeft(m[2], "0") == "" {
		return ""
	}
	return strings.TrimLeft(m[1], "0") + "x" + strings.TrimLeft(m[2], "0")
}

// A tile's squares as the map viewer remembers them: "3x2", "1.5x0.75".
var tileSizeValue = regexp.MustCompile(`^\d{1,3}(\.\d{1,3})?x\d{1,3}(\.\d{1,3})?$`)

/* SDOC: API
* GET /dnd/dungeon/pictures — A Map's Pictures to Show
	Every picture in the =images= folder beside a map's org file, and in its subfolders, which
	are its categories (=images/npcs/=, =images/monsters/=...). Fetch one with
	=GET /dnd/dungeon/image= and its =path=.

	*Method:* =GET=

	*Query Parameters:*
	| Parameter | Type   | Required | Description              |
	|-----------+--------+----------+--------------------------|
	| =file=    | string | yes      | The map's org file.      |
	| =folder=  | string | no       | =images= (the default), =tokens= or =tiles=. |

	*Response:* ={Ok, Dir, Pictures: [{path, name, category, size, still, shared}], Categories, Shared}=;
	no folder is an empty list, not an error. A token's =size= is =large= when its folder's
	=tokens.json= says so. The shared folders' (=dndSharedPath=, one or several, in order) come
	after the map's own, their paths starting =@shared/=; =Shared= says whether there is one. A token may be a video (=.webm=,
	=.mp4=), with =still= the picture of the same name beside it. A tile's =size= is its squares
	(=3x2=), as remembered or as its file's name says (=Room_3x2.png=), else empty. =tags= are
	the GM's words for it, kept in the folder's json (=tokens.json=, =tiles.json=, =images.json=).
	EDOC */
func RequestDndDungeonPictures(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	fname, ok := insideOrgDirs(strings.TrimSpace(r.URL.Query().Get("file")))
	if !ok {
		dndError(w, http.StatusBadRequest, "the file has to be inside one of the org directories")
		return
	}
	folder, ok := showFolder(r.URL.Query().Get("folder"))
	if !ok {
		dndError(w, http.StatusBadRequest, "the folder is images, tokens or tiles")
		return
	}
	base := filepath.Dir(fname)
	dir := filepath.Join(base, folder)
	cats := map[string]bool{}
	pics := walkShow(dir, folder+"/", folder, false, cats)
	sort.Slice(pics, func(i, j int) bool {
		if pics[i].Category != pics[j].Category {
			return pics[i].Category < pics[j].Category
		}
		return strings.ToLower(pics[i].Name) < strings.ToLower(pics[j].Name)
	})
	// The shared folders' after the map's own (unless one is the map's own),
	// each in turn; a path already listed by an earlier one is that one's.
	shareds := sharedDirs()
	hasShared := len(shareds) > 0
	more := []showPicture{}
	listed := map[string]bool{}
	for _, shared := range shareds {
		top := filepath.Join(shared, folder)
		if filepath.Clean(top) == filepath.Clean(dir) {
			continue
		}
		for _, pic := range walkShow(top, sharedPrefix+folder+"/", folder, true, cats) {
			if !listed[pic.Path] {
				listed[pic.Path] = true
				more = append(more, pic)
			}
		}
	}
	sort.SliceStable(more, func(i, j int) bool {
		if more[i].Category != more[j].Category {
			return more[i].Category < more[j].Category
		}
		return strings.ToLower(more[i].Name) < strings.ToLower(more[j].Name)
	})
	pics = append(pics, more...)
	list := []string{}
	for c := range cats {
		list = append(list, c)
	}
	sort.Strings(list)
	dndJson(w, map[string]interface{}{"Ok": true, "Dir": dir, "Pictures": pics, "Categories": list, "Shared": hasShared})
}

// A name safe for a file or a folder: letters, digits, spaces and a little
// punctuation (no dots, no slashes), not too long.
var unsafeName = regexp.MustCompile(`[^\p{L}\p{N} _(),&'-]+`)

func safeShowName(s string) string {
	s = strings.TrimSpace(unsafeName.ReplaceAllString(s, " "))
	s = strings.Join(strings.Fields(s), " ")
	if len([]rune(s)) > 80 {
		s = string([]rune(s)[:80])
	}
	return strings.TrimSpace(s)
}

var showClient = &http.Client{Timeout: 25 * time.Second}

// fetchShow gets what a url points at, no more than the limit, as a browser
// would ask for it (some sites refuse anything else).
func fetchShow(u string) ([]byte, string, error) {
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0 Safari/537.36")
	req.Header.Set("Accept", "image/avif,image/webp,image/png,image/*,text/html;q=0.9,*/*;q=0.8")
	resp, err := showClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, "", fmt.Errorf("%s answered %s", req.URL.Host, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, showMaxBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(b) > showMaxBytes {
		return nil, "", fmt.Errorf("that is more than %d MB", showMaxBytes>>20)
	}
	return b, resp.Request.URL.String(), nil
}

var (
	metaTag  = regexp.MustCompile(`(?is)<meta\s[^>]*>`)
	linkTag  = regexp.MustCompile(`(?is)<link\s[^>]*>`)
	imgTag   = regexp.MustCompile(`(?is)<img\s[^>]*>`)
	titleTag = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	attrRe   = regexp.MustCompile(`(?is)([a-z:_-]+)\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)`)
)

func tagAttrs(tag string) map[string]string {
	out := map[string]string{}
	for _, m := range attrRe.FindAllStringSubmatch(tag, -1) {
		v := strings.Trim(m[2], `"'`)
		out[strings.ToLower(m[1])] = strings.ReplaceAll(v, "&amp;", "&")
	}
	return out
}

// pagePicture is the picture a page offers as its own - what a link preview
// shows: og:image, twitter:image, an image_src link, else its first picture.
// Also the page's title, for a name.
func pagePicture(page []byte, at string) (string, string) {
	html := string(page)
	title, ogTitle := "", ""
	if m := titleTag.FindStringSubmatch(html); m != nil {
		title = strings.TrimSpace(m[1])
	}
	found := ""
	for _, t := range metaTag.FindAllString(html, -1) {
		if a := tagAttrs(t); strings.EqualFold(a["property"], "og:title") && ogTitle == "" {
			ogTitle = strings.TrimSpace(a["content"])
		}
	}
	for _, want := range []string{"og:image:secure_url", "og:image", "og:image:url", "twitter:image", "twitter:image:src"} {
		for _, t := range metaTag.FindAllString(html, -1) {
			a := tagAttrs(t)
			if (strings.EqualFold(a["property"], want) || strings.EqualFold(a["name"], want)) && a["content"] != "" {
				found = a["content"]
				break
			}
		}
		if found != "" {
			break
		}
	}
	// The page's own name for itself, else its title without the site's name
	// on the end ("Owlbear - Wikipedia").
	if ogTitle != "" {
		title = ogTitle
	}
	for _, sep := range []string{" | ", " - ", " — ", " · "} {
		if i := strings.LastIndex(title, sep); i > 0 && len(title)-i-len(sep) <= 32 {
			title = strings.TrimSpace(title[:i])
			break
		}
	}
	if found == "" {
		for _, t := range linkTag.FindAllString(html, -1) {
			if a := tagAttrs(t); strings.EqualFold(a["rel"], "image_src") && a["href"] != "" {
				found = a["href"]
				break
			}
		}
	}
	if found == "" {
		for _, t := range imgTag.FindAllString(html, -1) {
			if a := tagAttrs(t); a["src"] != "" && !strings.HasPrefix(a["src"], "data:") {
				found = a["src"]
				break
			}
		}
	}
	if found == "" {
		return "", title
	}
	base, err := url.Parse(at)
	ref, err2 := url.Parse(found)
	if err != nil || err2 != nil {
		return "", title
	}
	return base.ResolveReference(ref).String(), title
}

/* SDOC: API
* POST /dnd/dungeon/pictures — Add a Picture to Show
	Writes a picture into the =images= folder beside a map's org file (made if missing), in a
	category's subfolder when one is named. The picture comes as =data= (base64, as dropped or
	pasted) or as a =url=: a picture's own url is fetched as it is, and a page's url has its
	picture found the way a link preview finds it (=og:image=, =twitter:image=, then its first
	picture). Only JPEG, PNG, WebP and GIF are kept, whatever the name says. A name already taken
	gets a number.

	*Method:* =POST=

	With =folder: tokens= it goes into the =tokens= folder instead, and =size: large= marks it a
	large token (two squares by two on the map).

	With =shared: true= it goes into the shared folder (=dndSharedPath=) instead, for every map.

	With =folder: tiles= it goes into the =tiles= folder, and =size= is its squares (=3x2=).
	=tags= are kept for it in the folder's json.

	An archive (zip, 7z, rar, tar and its compressed kinds, up to 300 MB) is kept as it is when
	=filename= names one and its bytes are one: it is then a folder of pictures of its own.

	*Request Body:* ={file, folder, category, name, filename, size, tags, shared, data | url}=

	*Response:* ={Ok, Msg, Path, Name, Category}=
	EDOC */
func PostDndDungeonPictures(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	r.Body = http.MaxBytesReader(w, r.Body, showMaxArchive/3*4+(1<<20))
	var req struct {
		File     string   `json:"file"`
		Category string   `json:"category"`
		Name     string   `json:"name"`
		Filename string   `json:"filename"`
		Data     string   `json:"data"`
		Url      string   `json:"url"`
		Folder   string   `json:"folder"`
		Size     string   `json:"size"`
		Tags     []string `json:"tags"`
		Shared   bool     `json:"shared"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		dndError(w, http.StatusBadRequest, "could not read request: %s", err)
		return
	}
	// Where it goes: beside the map, or into the shared folder.
	var home, as string
	if req.Shared {
		dir, ok := sharedDir()
		if !ok {
			dndError(w, http.StatusBadRequest, "there is no shared folder: set dndSharedPath")
			return
		}
		home, as = dir, sharedPrefix
	} else {
		fname, ok := insideOrgDirs(strings.TrimSpace(req.File))
		if !ok || filepath.Ext(fname) != ".org" {
			dndError(w, http.StatusBadRequest, "the file has to be an org file inside one of the org directories")
			return
		}
		home = filepath.Dir(fname)
	}
	folder, ok := showFolder(req.Folder)
	if !ok {
		dndError(w, http.StatusBadRequest, "the folder is images, tokens or tiles")
		return
	}
	pic, name, code, err := takePicture(req.Data, req.Url, req.Name)
	if err != nil {
		dndError(w, code, "%s", err)
		return
	}
	ext := pictureExt(pic)
	if suffix := archiveSuffix(req.Filename); suffix != "" && looksArchive(pic) {
		// A pack as it came: listed as a folder of its own.
		ext = suffix
		if _, stem := archiveKind(req.Filename); name == "" || name == req.Filename {
			name = stem
		}
		if len(pic) > showMaxArchive {
			dndError(w, http.StatusRequestEntityTooLarge, "that is more than %d MB", showMaxArchive>>20)
			return
		}
	} else if ext == "" {
		dndError(w, http.StatusUnsupportedMediaType, "that is not a JPEG, PNG, WebP or GIF picture, or an archive of them")
		return
	} else if len(pic) > showMaxBytes {
		dndError(w, http.StatusRequestEntityTooLarge, "that is more than %d MB", showMaxBytes>>20)
		return
	}
	top := filepath.Join(home, folder)
	dir := top
	cat := safeShowName(req.Category)
	if cat != "" {
		dir = filepath.Join(dir, cat)
	}
	if _, ok := insideOrgDirs(dir); !ok && !req.Shared {
		dndError(w, http.StatusBadRequest, "not a folder inside the org directories")
		return
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		dndError(w, http.StatusInternalServerError, "%s", err)
		return
	}
	stem := safeShowName(name)
	if stem == "" {
		stem = "picture " + time.Now().Format("2006-01-02 150405")
	}
	p := filepath.Join(dir, stem+ext)
	for i := 2; ; i++ {
		if _, err := os.Stat(p); os.IsNotExist(err) {
			break
		}
		p = filepath.Join(dir, fmt.Sprintf("%s %d%s", stem, i, ext))
	}
	if err := os.WriteFile(p, pic, 0644); err != nil {
		dndError(w, http.StatusInternalServerError, "%s", err)
		return
	}
	tags := cleanPictureTags(req.Tags)
	tileSize := folder == "tiles" && tileSizeValue.MatchString(req.Size)
	if (folder == "tokens" && req.Size == "large") || tileSize || len(tags) > 0 {
		inTop, _ := filepath.Rel(top, p)
		key := filepath.ToSlash(inTop)
		t := readTokenSizes(top)
		if folder == "tokens" && req.Size == "large" || tileSize {
			t.Sizes[key] = req.Size
		}
		if len(tags) > 0 {
			t.Tags[key] = tags
		}
		writeTokenSizes(top, t)
	}
	rel, _ := filepath.Rel(home, p)
	dndJson(w, map[string]interface{}{"Ok": true, "Msg": "Added " + filepath.Base(p),
		"Path": as + filepath.ToSlash(rel), "Name": strings.TrimSuffix(filepath.Base(p), ext), "Category": cat})
}

// The most an archive added may weigh.
const showMaxArchive = 300 << 20

// archiveSuffix is the ending an archive of this name is kept with, "" when
// it is not one.
func archiveSuffix(name string) string {
	low := strings.ToLower(name)
	for _, k := range archiveKinds {
		if strings.HasSuffix(low, k.suffix) {
			return k.suffix
		}
	}
	return ""
}

// looksArchive is whether the bytes begin as an archive does: zip, 7z, rar,
// gzip, bzip2, xz, zstd, or a plain tar.
func looksArchive(b []byte) bool {
	for _, m := range [][]byte{{'P', 'K', 3, 4}, {'7', 'z', 0xBC, 0xAF, 0x27, 0x1C}, []byte("Rar!\x1a\x07"), {0x1f, 0x8b}, []byte("BZh"), {0xFD, '7', 'z', 'X', 'Z', 0}, {0x28, 0xB5, 0x2F, 0xFD}} {
		if len(b) >= len(m) && string(b[:len(m)]) == string(m) {
			return true
		}
	}
	return len(b) > 262 && string(b[257:262]) == "ustar"
}

// takePicture is a picture sent as base64, or fetched from a url (a page's own
// picture, when the url is a page), and a name for it: the one asked for, else
// the page's title or the picture's file name. The status is for an error.
func takePicture(data, link, name string) ([]byte, string, int, error) {
	switch {
	case data != "":
		d := data
		if i := strings.Index(d, ","); strings.HasPrefix(d, "data:") && i > 0 {
			d = d[i+1:]
		}
		b, err := base64.StdEncoding.DecodeString(d)
		if err != nil {
			return nil, "", http.StatusBadRequest, fmt.Errorf("the picture is not base64: %s", err)
		}
		return b, name, 0, nil
	case link != "":
		u, err := url.Parse(strings.TrimSpace(link))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, "", http.StatusBadRequest, fmt.Errorf("%q is not a web address", link)
		}
		b, at, err := fetchShow(u.String())
		if err != nil {
			return nil, "", http.StatusBadGateway, fmt.Errorf("could not fetch it: %s", err)
		}
		if pictureExt(b) == "" {
			// A page: find its picture.
			src, title := pagePicture(b, at)
			if src == "" {
				return nil, "", http.StatusUnprocessableEntity, fmt.Errorf("that page has no picture to take")
			}
			if b, _, err = fetchShow(src); err != nil {
				return nil, "", http.StatusBadGateway, fmt.Errorf("could not fetch its picture: %s", err)
			}
			if name == "" {
				name = title
			}
			u, _ = url.Parse(src)
		}
		if name == "" && u != nil {
			name = strings.TrimSuffix(filepath.Base(u.Path), filepath.Ext(u.Path))
		}
		return b, name, 0, nil
	}
	return nil, "", http.StatusBadRequest, fmt.Errorf("send the picture as data or a url")
}

/* SDOC: API
* POST /dnd/picture/fetch — Fetch a Picture from the Web
	What =POST /dnd/dungeon/pictures= does with a url, without keeping it: the picture, or a
	page's own picture, handed back as a data url, so the token maker can work on it in the
	browser (a picture from another site would taint its canvas).

	*Method:* =POST=

	*Request Body:* ={url}=

	*Response:* ={Ok, Msg, Data, Name}=, =Data= a =data:= url.
	EDOC */
func PostDndPictureFetch(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	var req struct {
		Url string `json:"url"`
	}
	if !dndBody(w, r, &req) {
		return
	}
	b, name, code, err := takePicture("", req.Url, "")
	if err != nil {
		dndError(w, code, "%s", err)
		return
	}
	ext := pictureExt(b)
	if ext == "" {
		dndError(w, http.StatusUnsupportedMediaType, "that is not a JPEG, PNG, WebP or GIF picture")
		return
	}
	mime := map[string]string{".jpg": "image/jpeg", ".png": "image/png", ".webp": "image/webp", ".gif": "image/gif"}[ext]
	dndJson(w, map[string]interface{}{"Ok": true, "Name": safeShowName(name), "Data": "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b)})
}

// A picture or token beside a map, by its path relative to the org file,
// inside the folder named.
func showPath(fname, folder, rel string) (string, string, bool) {
	top := filepath.Join(filepath.Dir(fname), folder)
	p := filepath.Clean(filepath.Join(filepath.Dir(fname), filepath.FromSlash(rel)))
	in, err := filepath.Rel(top, p)
	if err != nil || in == "." || strings.HasPrefix(in, "..") || strings.Contains(rel, "..") {
		return "", "", false
	}
	return p, top, true
}

/* SDOC: API
* POST /dnd/dungeon/pictures/edit — Size or Put Away a Token or Picture
	For a picture, token or tile beside a map (its =path= relative to the org file): =size=
	(=small= or =large=) sets a token's size in its folder's =tokens.json=, and a tile's squares
	(=3x2=, or empty to forget them) in =tiles.json=; =tags= (a list, empty for none) sets its
	tags, in a picture in an archive too; =name= a name to show in place of its file's (empty: its
	file's again - the file is never moved, as maps refer to it by its path); =delete: true= moves it into a hidden =.deleted= folder
	in its folder (never listed, so it can be fished back out).

	*Method:* =POST=

	*Request Body:* ={file, folder, path, size, tags, name, delete}=

	*Response:* ={Ok, Msg}=
	EDOC */
func PostDndDungeonPictureEdit(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	var req struct {
		File   string `json:"file"`
		Folder string `json:"folder"`
		Path   string `json:"path"`
		Size   string    `json:"size"`
		Tags   *[]string `json:"tags"`
		Name   *string   `json:"name"`
		Delete bool      `json:"delete"`
	}
	if !dndBody(w, r, &req) {
		return
	}
	fname, ok := insideOrgDirs(strings.TrimSpace(req.File))
	if (!ok || filepath.Ext(fname) != ".org") && !strings.HasPrefix(req.Path, sharedPrefix) {
		dndError(w, http.StatusBadRequest, "the file has to be an org file inside one of the org directories")
		return
	}
	folder, ok := showFolder(req.Folder)
	if !ok {
		dndError(w, http.StatusBadRequest, "the folder is images, tokens or tiles")
		return
	}
	p, top, ok := resolveShow(fname, folder, req.Path)
	if !ok {
		dndError(w, http.StatusBadRequest, "not a picture in the %s folder", folder)
		return
	}
	_, inZip, zipped := splitArchive(p)
	if _, err := os.Stat(p); err != nil && !(zipped && inZip != "") {
		dndError(w, http.StatusNotFound, "no picture at %s", req.Path)
		return
	}
	in, _ := filepath.Rel(top, p)
	key := filepath.ToSlash(in)
	if req.Delete && zipped {
		dndError(w, http.StatusBadRequest, "that one is inside an archive: take it out of the archive to put it away")
		return
	}
	if req.Delete {
		bin := filepath.Join(top, ".deleted")
		if err := os.MkdirAll(bin, 0755); err != nil {
			dndError(w, http.StatusInternalServerError, "%s", err)
			return
		}
		to := filepath.Join(bin, time.Now().Format("20060102-150405 ")+filepath.Base(p))
		if err := os.Rename(p, to); err != nil {
			dndError(w, http.StatusInternalServerError, "%s", err)
			return
		}
		t := readTokenSizes(top)
		_, had := t.Sizes[key]
		_, tagged := t.Tags[key]
		_, named := t.Names[key]
		if had || tagged || named {
			delete(t.Sizes, key)
			delete(t.Tags, key)
			delete(t.Names, key)
			writeTokenSizes(top, t)
		}
		dndJson(w, map[string]interface{}{"Ok": true, "Msg": "Put away " + filepath.Base(p)})
		return
	}
	if req.Name != nil {
		t := readTokenSizes(top)
		if n := strings.Join(strings.Fields(*req.Name), " "); n != "" {
			if len([]rune(n)) > 80 {
				n = string([]rune(n)[:80])
			}
			t.Names[key] = n
		} else {
			delete(t.Names, key)
		}
		if err := writeTokenSizes(top, t); err != nil {
			dndError(w, http.StatusInternalServerError, "%s", err)
			return
		}
		dndJson(w, map[string]interface{}{"Ok": true, "Msg": "Renamed"})
		return
	}
	if req.Tags != nil {
		t := readTokenSizes(top)
		if tags := cleanPictureTags(*req.Tags); len(tags) > 0 {
			t.Tags[key] = tags
		} else {
			delete(t.Tags, key)
		}
		if err := writeTokenSizes(top, t); err != nil {
			dndError(w, http.StatusInternalServerError, "%s", err)
			return
		}
		dndJson(w, map[string]interface{}{"Ok": true, "Msg": "Tagged " + filepath.Base(p)})
		return
	}
	if folder == "tiles" {
		if req.Size != "" && !tileSizeValue.MatchString(req.Size) {
			dndError(w, http.StatusBadRequest, "a tile's size is its squares across and down: 3x2")
			return
		}
		t := readTokenSizes(top)
		if req.Size == "" {
			delete(t.Sizes, key)
		} else {
			t.Sizes[key] = req.Size
		}
		if err := writeTokenSizes(top, t); err != nil {
			dndError(w, http.StatusInternalServerError, "%s", err)
			return
		}
		dndJson(w, map[string]interface{}{"Ok": true, "Msg": filepath.Base(p) + " is " + req.Size + " squares"})
		return
	}
	if folder != "tokens" || (req.Size != "small" && req.Size != "large") {
		dndError(w, http.StatusBadRequest, "a token's size is small or large")
		return
	}
	t := readTokenSizes(top)
	if req.Size == "large" {
		t.Sizes[key] = "large"
	} else {
		delete(t.Sizes, key)
	}
	if err := writeTokenSizes(top, t); err != nil {
		dndError(w, http.StatusInternalServerError, "%s", err)
		return
	}
	dndJson(w, map[string]interface{}{"Ok": true, "Msg": filepath.Base(p) + " is " + req.Size})
}
