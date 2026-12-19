package orgs

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/ihdavids/orgs/internal/common/dnd"
	"github.com/ihdavids/orgs/internal/common/dnd/randgen"
)

// Keeping a tavern from the DM screen's forge (randgen.Tavern, tavern.go):
// one heading in taverns.org beside the sessions, with its people under it.
//
//	* The Badger and Sword  :tavern:badger_and_sword:
//	** On the board / In the room / Gossip / Going wrong today
//	** Urjhan Turnuroth  :npc:badger_and_sword:
//
// The people are ordinary roster NPCs (tagged :npc:, read by prepScan in any
// file), so they turn up on the prep table and the DM screen's shelf; the
// tavern's own tag says where each was met, their TAVERN property links
// back, and the tavern page links to each of them by id.

const dndTavernFile = "taverns.org"

// orgCell is text fit for an org table cell.
func orgCell(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "|", `\vert{}`), "\n", " ")
}

// npcLines is a roster heading for one generated character.
func npcLines(it randgen.Item, id, role, where, tavernLink, tag string, now time.Time) []string {
	out := []string{"** " + it.Title + "  :npc:" + tag + ":", ":PROPERTIES:", ":ID:       " + id}
	att := ""
	body := []string{}
	for _, l := range strings.Split(strings.TrimRight(it.Body, "\n"), "\n") {
		if strings.HasPrefix(l, "- Attitude :: ") {
			att = strings.TrimPrefix(l, "- Attitude :: ")
			continue
		}
		if strings.TrimSpace(l) != "" {
			body = append(body, l)
		}
	}
	for _, kv := range [][2]string{{"ROLE", role}, {"WHERE", where}, {"TAVERN", tavernLink}, {"ATTITUDE", att}, {"MET", dnd.OrgStamp(now)}} {
		if kv[1] != "" {
			out = append(out, ":"+kv[0]+":"+strings.Repeat(" ", max(1, 9-len(kv[0])))+kv[1])
		}
	}
	out = append(out, ":END:")
	return append(out, body...)
}

var truthWords = map[string]string{"true": "true", "false": "false", "half": "half-true"}

// tavernLines writes a tavern and its people.
func tavernLines(t randgen.Tavern, now time.Time) ([]string, []string) {
	tid := uuid.NewString()
	link := "[[id:" + tid + "][" + t.Name + "]]"
	bid := uuid.NewString()
	ids := make([]string, len(t.Patrons))
	for i, p := range t.Patrons {
		if p.Npc != nil {
			ids[i] = uuid.NewString()
		}
	}
	out := []string{
		"* " + t.Name + "  :tavern:" + t.Slug + ":",
		":PROPERTIES:",
		":ID:       " + tid,
		":TAVERN:   " + t.Slug,
		":WHERE:    " + t.Place,
		":QUALITY:  " + t.Quality,
		":THEME:    " + t.ThemeName,
		":ADDED:    " + dnd.OrgStamp(now),
		":END:",
	}
	field := func(k, v string) {
		if strings.TrimSpace(v) != "" {
			out = append(out, "- "+k+" :: "+v)
		}
	}
	field("Prices", t.Prices)
	field("Sign", t.Sign)
	field("Sight", t.Sight)
	field("Sound", t.Sound)
	field("Smell", t.Smell)
	field("Known for", t.Known)
	field("Tonight", t.Tonight)
	field("Behind the bar", "[[id:"+bid+"]["+t.Bartender.Title+"]], "+strings.TrimSpace(tavernFieldOf(t.Bartender.Body, "Occupation")))
	for _, s := range t.Staff {
		field("Staff", s)
	}

	out = append(out, "** On the board", "| | Price | |", "|-+-+-|")
	for _, m := range t.Food {
		out = append(out, "| "+orgCell(m.Name)+" | "+m.Price+" | "+orgCell(m.Note)+" |")
	}
	out = append(out, "|-+-+-|")
	for _, m := range t.Drink {
		out = append(out, "| "+orgCell(m.Name)+" | "+m.Price+" | "+orgCell(m.Note)+" |")
	}

	out = append(out, "** In the room")
	for i, p := range t.Patrons {
		who := p.Who
		if p.Npc != nil {
			who = "[[id:" + ids[i] + "][" + p.Npc.Title + "]]" + strings.TrimPrefix(p.Who, p.Npc.Title)
		}
		out = append(out, "- "+who+". "+p.Doing+" "+p.Quirk)
	}

	out = append(out, "** Gossip")
	for _, g := range t.Gossip {
		out = append(out, "- "+g.Told+" /("+truthWords[g.Truth]+")/",
			"  - Heard from :: "+g.Source, "  - Really :: "+g.Really)
		if g.Why != "" {
			k := "Why"
			if g.Truth == "half" {
				k = "Danger"
			}
			out = append(out, "  - "+k+" :: "+g.Why)
		}
	}

	out = append(out, "** Going wrong today")
	for _, tr := range t.Trouble {
		out = append(out, "- "+tr)
	}

	names := []string{t.Bartender.Title}
	out = append(out, npcLines(t.Bartender, bid, strings.TrimSpace(tavernFieldOf(t.Bartender.Body, "Occupation")), t.Name, link, t.Slug, now)...)
	for i, p := range t.Patrons {
		if p.Npc == nil {
			continue
		}
		names = append(names, p.Npc.Title)
		role := "patron, " + tavernFieldOf(p.Npc.Body, "Occupation")
		out = append(out, npcLines(*p.Npc, ids[i], role, t.Name, link, t.Slug, now)...)
	}
	return out, names
}

func tavernFieldOf(body, label string) string {
	for _, l := range strings.Split(body, "\n") {
		if strings.HasPrefix(l, "- "+label+" :: ") {
			return strings.TrimPrefix(l, "- "+label+" :: ")
		}
	}
	return ""
}

/* SDOC: API
* POST /dnd/tavern/save — Keep a Tavern
	A tavern from the forge's =tavernstory= generator (the =data= of its result), written
	as one heading at the end of =taverns.org= in the session folder: its description, the
	board, the room, the gossip with each rumour's truth, and what is going wrong today.
	The bartender and every patron with a story go under it as roster NPCs, tagged =:npc:=
	and the tavern's own tag (=TAVERN=), with a =TAVERN= property linking back; the
	tavern page links to each of them.

	*Request Body:* ={tavern}=

	*Response:* ={ok, file, line, names}=: the file and the tavern's line (zero based), and
	the people added to the roster.
	EDOC */
func PostDndTavernSave(w http.ResponseWriter, r *http.Request) {
	AccessControl(&w)
	var req struct {
		Tavern randgen.Tavern `json:"tavern"`
	}
	if !dndBody(w, r, &req) {
		return
	}
	t := req.Tavern
	if strings.TrimSpace(t.Name) == "" || t.Slug == "" || t.Bartender.Title == "" {
		dndError(w, http.StatusBadRequest, "that is not a whole tavern")
		return
	}
	dndLogLock.Lock()
	defer dndLogLock.Unlock()
	fname, lines, err := prepNewFile(dndTavernFile, "Taverns")
	if err != nil {
		dndError(w, http.StatusBadRequest, "%s", err)
		return
	}
	before := append([]string{}, lines...)
	lines = append(trimEnd(lines), "")
	at := len(lines)
	add, names := tavernLines(t, time.Now())
	lines = append(lines, add...)
	if err := writePrep(fname, before, lines, "a tavern"); err != nil {
		dndError(w, http.StatusInternalServerError, "%s", err)
		return
	}
	dndJson(w, map[string]interface{}{"ok": true, "file": fname, "line": at, "names": names})
}
