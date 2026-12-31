#!/usr/bin/env python3
"""Generate orgs' Pathfinder 2e data from the Foundry VTT pf2e system's packs.

Reads a checkout of https://github.com/foundryvtt/pf2e (only packs/pf2e is
needed; a sparse clone is enough) and writes the core subset - the remaster
books published under the ORC licence: Player Core, Player Core 2, GM Core and
Monster Core - into internal/common/pf2e/data as gzipped JSON:

    git clone --depth 1 --filter=blob:none --sparse https://github.com/foundryvtt/pf2e.git pf2e
    (cd pf2e && git sparse-checkout set packs/pf2e/ancestries packs/pf2e/ancestry-features \\
        packs/pf2e/heritages packs/pf2e/backgrounds packs/pf2e/classes packs/pf2e/class-features \\
        packs/pf2e/feats packs/pf2e/equipment packs/pf2e/spells packs/pf2e/conditions \\
        packs/pf2e/pathfinder-monster-core packs/pf2e/deities static/lang)
    python3 -I tools/pf2e/gen_core.py pf2e

The records are rewritten into a smaller model (see internal/common/pf2e/types.go):
descriptions become plain text, Foundry's rule elements become the few facts the
engine plays with (proficiency ranks a feature grants, the subclass a feature
asks to be chosen). Do not hand edit the output: change this script and run it
again. Treat the checkout as untrusted input: this script only reads JSON.
"""

import gzip
import html
import json
import os
import re
import sys

CORE = {"Pathfinder Player Core", "Pathfinder Player Core 2", "Pathfinder GM Core", "Pathfinder Monster Core"}

# The deities Player Core prints (their records live in Divine Mysteries, ORC).
CORE_DEITIES = {
    "Abadar", "Asmodeus", "Calistria", "Cayden Cailean", "Desna", "Erastil", "Gorum", "Gozreh", "Iomedae",
    "Irori", "Lamashtu", "Nethys", "Norgorber", "Pharasma", "Rovagug", "Sarenrae", "Shelyn", "Torag",
    "Urgathoa", "Zon-Kuthon",
}

# How each core class casts: tradition (or where it comes from) and kind.
CASTING = {
    "bard": ("occult", "spontaneous"), "cleric": ("divine", "prepared"), "druid": ("primal", "prepared"),
    "oracle": ("divine", "spontaneous"), "sorcerer": ("bloodline", "spontaneous"), "witch": ("patron", "prepared"),
    "wizard": ("arcane", "prepared"),
}

ATTRS = ["str", "dex", "con", "int", "wis", "cha"]


def slug(s):
    s = s.lower().replace("'", "").replace("’", "")
    return re.sub(r"[^a-z0-9]+", "-", s).strip("-")


def ref(item):
    """The id of the record a class's feature list points at (its uuid names
    it; the list's own label may differ: "Hexes" is Hex Spells)."""
    return slug(item.get("uuid", "").rsplit(".", 1)[-1] or item["name"])


def load(root, pack):
    out = []
    for dp, _, fs in os.walk(os.path.join(root, pack)):
        for f in sorted(fs):
            if not f.endswith(".json") or f.startswith("_"):
                continue
            with open(os.path.join(dp, f), encoding="utf-8") as fh:
                x = json.load(fh)
            if isinstance(x, dict):
                out.append(x)
    out.sort(key=lambda x: x["name"])
    return out


def book(x):
    return ((x.get("system") or {}).get("publication") or {}).get("title", "")


def is_core(x):
    return book(x) in CORE


# ---- text --------------------------------------------------------------------

def inline(m):
    """Foundry's enrichers into words."""
    kind, body, label = m.group(1), m.group(2), m.group(3)
    if label:
        return label
    if kind == "UUID":
        return body.rsplit(".", 1)[-1]
    if kind == "Damage":
        parts = re.findall(r"\(?([0-9d+\-]+)\)?\[([a-z,]+)\]", body)
        if parts:
            return " plus ".join(f"{d} {t.replace(',', ' ')}" for d, t in parts)
        return re.sub(r"[\[\]()]", " ", body).strip()
    if kind == "Check":
        bits = dict(p.split(":", 1) for p in body.split("|")[1:] if ":" in p)
        what = body.split("|")[0].replace("-", " ").title()
        dc = bits.get("dc")
        basic = " basic" if bits.get("basic") == "true" else ""
        return f"DC {dc}{basic} {what}" if dc and dc.isdigit() else f"{what}{basic}"
    if kind == "Localize":
        return localize(body)
    if kind == "Template":
        bits = dict(p.split(":", 1) for p in body.split("|")[1:] if ":" in p)
        return f"{bits.get('distance', '')}-foot {body.split('|')[0]}"
    return body


LANG = {}


def inline_roll(m):
    """[[/act subsist skill=survival]] reads Subsist; [[/act escape dc=32]]
    Escape (DC 32); [[/r 2d6 #fire]] 2d6; a {label} wins."""
    cmd, body, label = m.group(1), m.group(2), m.group(3)
    if label:
        return label
    if cmd == "act":
        words = body.split()
        name = words[0].replace("-", " ").title() if words else ""
        dc = next((w.split("=", 1)[1] for w in words[1:] if w.startswith("dc=")), "")
        return f"{name} (DC {dc})" if dc.isdigit() else name
    return re.sub(r"\s*#.*$", "", body).strip()


def localize(key):
    x = LANG
    for k in key.split("."):
        x = x.get(k) if isinstance(x, dict) else None
    return x if isinstance(x, str) else ""


def text(h):
    if not h:
        return ""
    if re.fullmatch(r"PF2E\.[A-Za-z0-9.]+", h.strip()):
        h = localize(h.strip()) or ""
    h = re.sub(r"<table.*?</table>", "", h, flags=re.S)
    h = re.sub(r"@Localize\[([A-Za-z0-9.]+)\]", lambda m: localize(m.group(1)), h)
    h = re.sub(r"@(UUID|Damage|Check|Template|Localize)\[((?:[^\[\]]|\[[^\]]*\])*)\](?:\{([^}]*)\})?", inline, h)
    h = re.sub(r"\[\[/([a-z]+) ([^\]]+)\]\](?:\{([^}]*)\})?", inline_roll, h)
    h = re.sub(r"<hr\s*/?>", "\n", h)
    h = re.sub(r"<li>", "\n- ", h)
    h = re.sub(r"</(p|h\d|li|ul|ol|div|table|tr)>", "\n", h)
    h = re.sub(r"<br\s*/?>", "\n", h)
    h = re.sub(r"<[^>]+>", "", h)
    h = html.unescape(h)
    h = re.sub(r"[ \t]+", " ", h)
    lines = [l.strip() for l in h.split("\n")]
    out = "\n".join(l for l in lines if l)
    return out.strip()


def traits(x):
    t = (x["system"].get("traits") or {})
    return t.get("value") or []


def rarity(x):
    return (x["system"].get("traits") or {}).get("rarity") or "common"


def actions(s):
    at = (s.get("actionType") or {}).get("value") or ""
    n = (s.get("actions") or {}).get("value")
    if at == "action":
        return str(n or 1)
    if at in ("reaction", "free"):
        return at
    return ""


def tidy(d):
    """Drop empty values, so the files stay small."""
    return {k: v for k, v in d.items() if v not in (None, "", [], {}, 0) or k in ("level", "rank")}


# ---- the packs ---------------------------------------------------------------

def classes(root, feats_by_name):
    out = []
    for x in load(root, "classes"):
        if not is_core(x):
            continue
        s = x["system"]
        cid = slug(x["name"])
        skill_choice = []
        for r in s.get("rules", []):
            if r.get("key") == "ChoiceSet" and isinstance(r.get("choices"), list):
                skill_choice = [c.get("value") for c in r["choices"] if isinstance(c.get("value"), str)]
        feats = sorted(((v["level"], ref(v)) for v in s["items"].values()))
        trad, kind = CASTING.get(cid, ("", ""))
        out.append(tidy({
            "id": cid, "name": x["name"], "book": book(x), "hp": s["hp"], "key": s["keyAbility"]["value"],
            "perception": s["perception"], "saves": s["savingThrows"], "attacks": {k: v for k, v in s["attacks"].items() if k != "other"},
            "defenses": s["defenses"], "trained": s["trainedSkills"]["value"], "trainedMore": s["trainedSkills"]["additional"],
            "skillChoice": skill_choice,
            "featLevels": {"ancestry": s["ancestryFeatLevels"]["value"], "class": s["classFeatLevels"]["value"],
                           "general": s["generalFeatLevels"]["value"], "skill": s["skillFeatLevels"]["value"]},
            "skillIncreases": s["skillIncreaseLevels"]["value"],
            "features": [{"level": l, "id": i} for l, i in feats],
            "tradition": trad, "casting": kind,
            "text": text(s["description"]["value"])[:1600],
        }))
    return out


PROF_STATS = {"perception", "fortitude", "reflex", "will", "simple", "martial", "advanced", "unarmed",
              "unarmored", "light", "medium", "heavy", "spellcasting"}


def feature_record(x, kind):
    s = x["system"]
    profs = {}
    for stat, v in ((s.get("subfeatures") or {}).get("proficiencies") or {}).items():
        key = stat if stat in PROF_STATS else "classdc"
        profs[key] = max(profs.get(key, 0), v.get("rank", 0))
    choose, grants = "", []
    for r in s.get("rules", []):
        k = r.get("key")
        if k == "ActiveEffectLike" and r.get("mode") == "upgrade":
            m = re.match(r"system\.skills\.([a-z]+)\.rank$", str(r.get("path")))
            if m and isinstance(r.get("value"), int):
                profs["skill:" + m.group(1)] = max(profs.get("skill:" + m.group(1), 0), r["value"])
            m = re.match(r"system\.proficiencies\.(?:attacks|defenses)\.([a-z]+)\.rank$", str(r.get("path")))
            if m and m.group(1) in PROF_STATS and isinstance(r.get("value"), int):
                profs[m.group(1)] = max(profs.get(m.group(1), 0), r["value"])
            if str(r.get("path")) == "system.proficiencies.spellcasting.rank" and isinstance(r.get("value"), int):
                profs["spellcasting"] = max(profs.get("spellcasting", 0), r["value"])
        if k == "ChoiceSet" and isinstance(r.get("choices"), dict):
            for f in r["choices"].get("filter") or []:
                if isinstance(f, str) and f.startswith("item:tag:"):
                    choose = f[len("item:tag:"):]
        if k == "GrantItem" and isinstance(r.get("uuid"), str) and "{" not in r["uuid"]:
            grants.append(slug(r["uuid"].rsplit(".", 1)[-1]))
    desc = s["description"]["value"]
    m = re.search(r"(?:Spell List|Tradition)</strong>\s*([a-z]+)", desc, re.I)
    tradition = m.group(1).lower() if m else ""
    for r in s.get("rules", []):
        # A witch's patron sets the tradition through an alias.
        if r.get("path") == "system.proficiencies.aliases.witch" and isinstance(r.get("value"), str):
            tradition = r["value"]
    return tidy({
        "id": slug(x["name"]), "name": x["name"], "kind": kind, "level": (s.get("level") or {}).get("value", 0),
        "traits": traits(x), "tags": (s.get("traits") or {}).get("otherTags") or s.get("otherTags") or [], "actions": actions(s),
        "profs": profs, "choose": choose, "grants": grants, "tradition": tradition,
        "text": text(desc),
    })


def class_features(root):
    # A feature a core class lists is kept whatever book it was first
    # printed in (weapon specialization still says Core Rulebook).
    wanted = set()
    for c in load(root, "classes"):
        if is_core(c):
            wanted |= {ref(v) for v in c["system"]["items"].values()}
    return [feature_record(x, "class") for x in load(root, "class-features") if is_core(x) or slug(x["name"]) in wanted]


def feats(root):
    out = []
    for x in load(root, "feats"):
        if not is_core(x):
            continue
        s = x["system"]
        cat = s.get("category") or ""
        if cat not in ("ancestry", "class", "general", "skill"):
            continue
        r = feature_record(x, cat)
        r["prereqs"] = [p.get("value") for p in (s.get("prerequisites") or {}).get("value") or [] if p.get("value")]
        r["rarity"] = rarity(x)
        out.append(tidy(r))
    return out


def ancestries(root):
    out = []
    for x in load(root, "ancestries"):
        if not is_core(x):
            continue
        s = x["system"]
        boosts = [v["value"] for v in s["boosts"].values()]
        fixed = [b[0] for b in boosts if len(b) == 1]
        free = sum(1 for b in boosts if len(b) > 1)
        out.append(tidy({
            "id": slug(x["name"]), "name": x["name"], "book": book(x), "hp": s["hp"], "size": s["size"], "speed": s["speed"],
            "boosts": fixed, "freeBoosts": free, "flaws": [v["value"][0] for v in s["flaws"].values() if v["value"]],
            "languages": s["languages"]["value"], "moreLanguages": s["additionalLanguages"]["value"],
            "vision": s.get("vision") or "", "traits": traits(x), "rarity": rarity(x),
            "features": [slug(v["name"]) for v in (s.get("items") or {}).values()],
            "text": text(s["description"]["value"])[:1500],
        }))
    return out


def ancestry_features(root):
    return [feature_record(x, "ancestry") for x in load(root, "ancestry-features") if is_core(x)]


def heritages(root):
    out = []
    for x in load(root, "heritages"):
        if not is_core(x):
            continue
        s = x["system"]
        anc = (s.get("ancestry") or {}) or {}
        out.append(tidy({
            "id": slug(x["name"]), "name": x["name"], "ancestry": anc.get("slug") or "", "traits": traits(x), "rarity": rarity(x),
            "text": text(s["description"]["value"]),
        }))
    return out


def backgrounds(root):
    out = []
    for x in load(root, "backgrounds"):
        if not is_core(x):
            continue
        s = x["system"]
        boosts = [v["value"] for v in s["boosts"].values()]
        out.append(tidy({
            "id": slug(x["name"]), "name": x["name"], "rarity": rarity(x),
            "boosts": boosts[0] if boosts and len(boosts[0]) < 6 else [],
            "skills": s["trainedSkills"].get("value") or [], "lore": s["trainedSkills"].get("lore") or [],
            "feat": [slug(v["name"]) for v in (s.get("items") or {}).values()][:1],
            "text": text(s["description"]["value"]).split("\nChoose two attribute")[0],
        }))
    return out


def spells(root):
    out = []
    for x in load(root, "spells"):
        if not is_core(x):
            continue
        s = x["system"]
        t = s.get("traits") or {}
        dmg = [f"{d.get('formula')} {d.get('type') or ''}".strip() for d in (s.get("damage") or {}).values()]
        save = ((s.get("defense") or {}).get("save") or {})
        defense = (("basic " if save.get("basic") else "") + save.get("statistic", "")) if save else ""
        if (s.get("defense") or {}).get("passive"):
            defense = (s["defense"]["passive"].get("statistic") or "").replace("-dc", "")
        area = s.get("area") or {}
        out.append(tidy({
            "id": slug(x["name"]), "name": x["name"], "rank": s["level"]["value"], "traditions": t.get("traditions") or [],
            "traits": t.get("value") or [], "rarity": t.get("rarity") or "common", "cast": (s.get("time") or {}).get("value", ""),
            "range": (s.get("range") or {}).get("value", ""), "area": f"{area.get('value')}-foot {area.get('type')}" if area else "",
            "targets": (s.get("target") or {}).get("value", ""), "defense": defense, "duration": (s.get("duration") or {}).get("value", ""),
            "damage": dmg, "cantrip": "cantrip" in (t.get("value") or []), "focus": "focus" in (t.get("value") or []),
            "text": text(s["description"]["value"]),
        }))
    return out


def price(s):
    p = (s.get("price") or {}).get("value") or {}
    return round(p.get("gp", 0) + p.get("sp", 0) / 10 + p.get("cp", 0) / 100 + p.get("pp", 0) * 10, 2)


def bulk(s):
    b = (s.get("bulk") or {}).get("value", 0)
    return "L" if b == 0.1 else str(b) if b else "-"


def equipment(root):
    weapons, armor, shields, gear = [], [], [], []
    for x in load(root, "equipment"):
        if not is_core(x):
            continue
        s, typ = x["system"], x["type"]
        base = tidy({"id": slug(x["name"]), "name": x["name"], "level": (s.get("level") or {}).get("value", 0), "price": price(s),
                     "bulk": bulk(s), "traits": traits(x), "rarity": rarity(x), "text": text(s["description"]["value"])[:900]})
        if typ == "weapon":
            d = s.get("damage") or {}
            base.update(tidy({"category": s.get("category"), "group": s.get("group") or "", "damage": f"{d.get('dice', 1)}{d.get('die', '')}",
                              "damageType": d.get("damageType", ""), "range": s.get("range") or 0,
                              "hands": (s.get("usage") or {}).get("value", ""), "reload": (s.get("reload") or {}).get("value") or ""}))
            weapons.append(base)
        elif typ == "armor":
            base.update(tidy({"category": s.get("category"), "ac": s.get("acBonus", 0), "dexCap": s.get("dexCap", 0) if s.get("category") != "unarmored" else 99,
                              "checkPenalty": s.get("checkPenalty", 0), "speedPenalty": s.get("speedPenalty", 0), "strength": s.get("strength") or 0,
                              "group": s.get("group") or ""}))
            armor.append(base)
        elif typ == "shield":
            base.update(tidy({"ac": s.get("acBonus", 0), "hardness": s.get("hardness", 0), "hp": (s.get("hp") or {}).get("max", 0)}))
            shields.append(base)
        elif typ in ("equipment", "consumable", "treasure", "backpack", "kit"):
            base["kind"] = typ
            gear.append(base)
    return weapons, armor, shields, gear


def creatures(root):
    out = []
    for x in load(root, "pathfinder-monster-core"):
        if x.get("type") != "npc":
            continue
        s = x["system"]
        a = s["attributes"]
        strikes, abilities, spells_ = [], [], []
        for it in x.get("items", []):
            st = it["system"]
            if it["type"] == "melee":
                dmg = " plus ".join(f"{r.get('damage')} {r.get('damageType')}" for r in (st.get("damageRolls") or {}).values())
                strikes.append(tidy({"name": it["name"], "bonus": (st.get("bonus") or {}).get("value", 0), "damage": dmg,
                                     "traits": (st.get("traits") or {}).get("value") or [],
                                     "ranged": bool((st.get("range") or {}).get("increment")) or any(t.startswith("range") for t in (st.get("traits") or {}).get("value") or []),
                                     "range": (st.get("range") or {}).get("increment") or 0}))
            elif it["type"] == "action":
                abilities.append(tidy({"name": it["name"], "actions": actions(st), "traits": (st.get("traits") or {}).get("value") or [],
                                       "category": st.get("category") or "", "text": text((st.get("description") or {}).get("value", ""))}))
            elif it["type"] == "spell":
                spells_.append(it["name"])
        res = lambda k: [f"{r.get('type')} {r.get('value', '')}".strip() for r in a.get(k) or []]
        out.append(tidy({
            "id": slug(x["name"]), "name": x["name"], "level": s["details"]["level"]["value"], "traits": s["traits"]["value"],
            "rarity": s["traits"].get("rarity") or "common", "size": (s["traits"].get("size") or {}).get("value", "med"),
            "perception": s["perception"]["mod"], "senses": [z.get("type") for z in s["perception"].get("senses") or []],
            "languages": (s["details"].get("languages") or {}).get("value") or [],
            "skills": {k: v.get("base", 0) for k, v in (s.get("skills") or {}).items()},
            "attrs": {k: v.get("mod", 0) for k, v in s["abilities"].items()},
            "ac": a["ac"]["value"], "hp": a["hp"]["max"], "hpNote": a["hp"].get("details", ""),
            "saves": {k: v["value"] for k, v in s["saves"].items()},
            "speed": a["speed"]["value"], "otherSpeeds": [f"{o.get('type')} {o.get('value')}" for o in a["speed"].get("otherSpeeds") or []],
            "immunities": [i.get("type") for i in a.get("immunities") or []], "resistances": res("resistances"), "weaknesses": res("weaknesses"),
            "strikes": strikes, "abilities": abilities, "spells": spells_,
            "text": text(s["details"].get("publicNotes", "")).split("\n")[0][:600],
        }))
    return out


def deities(root):
    out = []
    for x in load(root, "deities"):
        if x["name"] not in CORE_DEITIES:
            continue
        s = x["system"]
        out.append(tidy({
            "id": slug(x["name"]), "name": x["name"], "font": s.get("font") or [], "sanctification": (s.get("sanctification") or {}),
            "attribute": s.get("attribute") or [], "skill": s.get("skill") or [], "weapons": s.get("weapons") or [],
            "domains": (s.get("domains") or {}).get("primary") or [], "alternate": (s.get("domains") or {}).get("alternate") or [],
            "spells": {str(k): v.rsplit(".", 1)[-1] for k, v in (s.get("spells") or {}).items()},
            "edicts": "; ".join(text(e) for e in s.get("edicts") or []) if isinstance(s.get("edicts"), list) else text(s.get("edicts") or ""),
            "anathema": "; ".join(text(e) for e in s.get("anathema") or []) if isinstance(s.get("anathema"), list) else text(s.get("anathema") or ""),
            "text": text(s["description"]["value"]).split("\n")[0][:500],
        }))
    return out


def conditions(root):
    return [tidy({"id": slug(x["name"]), "name": x["name"], "valued": bool((x["system"].get("value") or {}).get("isValued")),
                  "text": text(x["system"]["description"]["value"])}) for x in load(root, "conditions") if is_core(x)]


def write(out_dir, name, data):
    path = os.path.join(out_dir, name + ".json.gz")
    raw = json.dumps(data, ensure_ascii=False, sort_keys=True, separators=(",", ":")).encode("utf-8")
    with open(path, "wb") as fh:
        # mtime 0: the same input writes the same bytes.
        with gzip.GzipFile(fileobj=fh, mode="wb", mtime=0, filename="") as gz:
            gz.write(raw)
    print(f"{name}: {len(data) if isinstance(data, list) else sum(len(v) for v in data.values())} records, {os.path.getsize(path) // 1024} KB")


def main():
    if len(sys.argv) < 2:
        sys.exit(__doc__)
    root = os.path.join(sys.argv[1], "packs", "pf2e")
    lang = os.path.join(sys.argv[1], "static", "lang", "en.json")
    if os.path.exists(lang):
        with open(lang, encoding="utf-8") as fh:
            LANG.update(json.load(fh))
    here = os.path.dirname(os.path.abspath(__file__))
    out_dir = sys.argv[2] if len(sys.argv) > 2 else os.path.join(here, "..", "..", "internal", "common", "pf2e", "data")
    os.makedirs(out_dir, exist_ok=True)
    w, a, sh, g = equipment(root)
    write(out_dir, "character", {
        "classes": classes(root, None), "classFeatures": class_features(root), "ancestries": ancestries(root),
        "ancestryFeatures": ancestry_features(root), "heritages": heritages(root), "backgrounds": backgrounds(root),
        "deities": deities(root), "conditions": conditions(root),
    })
    write(out_dir, "feats", feats(root))
    write(out_dir, "spells", spells(root))
    write(out_dir, "equipment", {"weapons": w, "armor": a, "shields": sh, "gear": g})
    write(out_dir, "creatures", creatures(root))


if __name__ == "__main__":
    main()
