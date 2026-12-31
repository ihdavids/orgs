"""Classes, subclasses, domains and domain cards from the Daggerheart SRD 2.0.

    python3 -I tools/daggerheart/parse_classes.py SRD.pdf OUTDIR

writes OUTDIR/classes.yaml (classes, subclasses, domains),
OUTDIR/cards.yaml (cards) and OUTDIR/sidebars.yaml (the druid's beastforms,
and the sheets class features point at: the ranger's companion, the
brawler's martial stances), in the shape of internal/common/daggerheart's
types.go. parse() and parse_sidebars() return the same records.

The SRD is Public Game Content under the Darrington Press Community Gaming
License. Reads the PDF with poppler's pdftotext (-bbox-layout, see
below): the line boxes tell headings from body text, where a paragraph
ends, and which column a line is in.
"""
import os
import re
import subprocess
import sys
import xml.etree.ElementTree as ET

CLASS_PAGES = (7, 31)
CARD_PAGES = (206, 224)

CLASSES = ['Assassin', 'Bard', 'Brawler', 'Druid', 'Guardian', 'Ranger', 'Rogue',
           'Seraph', 'Sorcerer', 'Warlock', 'Warrior', 'Witch', 'Wizard']
DOMAINS = ['Arcana', 'Blade', 'Bone', 'Codex', 'Dread', 'Grace', 'Midnight',
           'Sage', 'Splendor', 'Valor']
TRAITS = ['agility', 'strength', 'finesse', 'instinct', 'presence', 'knowledge']

# ------------------------------------------------------------ pdf lines
# pdftotext -bbox-layout gives every line with its box; a page has two
# columns, read left then right, top to bottom. Each line carries its box
# and the height of its tallest word: headings are taller than body text,
# and a line stopping short of the column's right edge ends a paragraph.

NS = '{http://www.w3.org/1999/xhtml}'
MID = 306.0

CHARS = {
    '\u2019': "'", '\u2018': "'", '\u201c': '"', '\u201d': '"',
    '\u2212': '-', '\u2011': '-', '\u2010': '-', '\u00ad': '',
    '\u00a0': ' ', '\ufb01': 'fi', '\ufb02': 'fl',
}


def clean(s):
    for a, b in CHARS.items():
        s = s.replace(a, b)
    return s


class Line:
    __slots__ = ('page', 'col', 'x0', 'y0', 'x1', 'y1', 'h', 'text')

    def __init__(self, page, col, x0, y0, x1, y1, h, text):
        self.page, self.col = page, col
        self.x0, self.y0, self.x1, self.y1 = x0, y0, x1, y1
        self.h, self.text = h, text

    def __repr__(self):
        return '%d%s %.0f-%.0f h%.1f %s' % (self.page, 'LR'[self.col], self.x0, self.x1, self.h, self.text)


def page_lines(pdf, first, last):
    """Lines of pages first..last, in reading order."""
    out = subprocess.run(['pdftotext', '-f', str(first), '-l', str(last), '-bbox-layout', pdf, '-'],
                         check=True, capture_output=True).stdout
    root = ET.fromstring(out)
    lines = []
    for n, page in enumerate(root.iter(NS + 'page'), start=first):
        width = float(page.get('width'))
        mine = []
        for line in page.iter(NS + 'line'):
            words = []
            for w in line.iter(NS + 'word'):
                x0, x1 = float(w.get('xMin')), float(w.get('xMax'))
                # Bleed from the facing page or the margin art.
                if x0 < 30 or x1 > width - 30:
                    continue
                words.append((x0, float(w.get('yMin')), x1, float(w.get('yMax')), clean(w.text or '')))
            if not words:
                continue
            x0 = min(w[0] for w in words)
            x1 = max(w[2] for w in words)
            y0 = min(w[1] for w in words)
            y1 = max(w[3] for w in words)
            h = max(w[3] - w[1] for w in words)
            text = ' '.join(w[4] for w in words if w[4]).strip()
            if not text:
                continue
            col = 0 if x0 < MID - 10 else 1
            mine.append(Line(n, col, x0, y0, x1, y1, h, text))
        # Page furniture: the running title and the page number.
        mine = [l for l in mine if not (l.y0 > 740 and (l.text == 'Daggerheart SRD' or l.text.isdigit()))]
        mine.sort(key=lambda l: (l.col, round(l.y0, 0), l.x0))
        lines.extend(mine)
    return lines


SMALL = {'a', 'an', 'and', 'as', 'at', 'by', 'for', 'from', 'in', 'of',
         'or', 'the', 'to', 'with'}


def slug(s):
    return re.sub(r'[^a-z0-9]+', '-', s.lower()).strip('-')


def title(s):
    """RUNE WARD -> Rune Ward, BOOK OF AVA -> Book of Ava."""
    out = []
    for i, w in enumerate(s.split()):
        parts = []
        for p in w.split('-'):
            low = p.lower()
            if i > 0 and low in SMALL and len(w.split('-')) == 1:
                parts.append(low)
            else:
                parts.append(low[:1].upper() + low[1:])
        out.append('-'.join(parts))
    return ' '.join(out)


def is_heading(l):
    t = l.text
    if t == 'SPHERE OF INFLUENCE EXAMPLES':  # a sidebar's heading, set small
        return True
    return (l.h >= 13.5 and t[0] not in '•◦' and t.upper() == t
            and re.search('[A-Z]{2}', t) is not None)


# ---------------------------------------------------------------- text

class Prose:
    """Turns a run of lines into paragraphs: joins wrapped lines, repairs
    hyphenation, writes bullets as "- " (and "◦" as "  - ")."""

    def __init__(self, lines, vocab):
        self.vocab = vocab
        self.colmax = {}
        for l in lines:
            k = (l.page, l.col)
            if l.h < 12.5:
                self.colmax[k] = max(self.colmax.get(k, 0), l.x1)

    def breaks(self, prev, line):
        """Whether line starts a new paragraph after prev."""
        if line.text[0] in '•◦':
            return True
        if prev is None:
            return True
        if not re.search(r'[.!?:"\')]$', prev.text):
            return False
        # A named piece ("Telepathy: Spend a Hope...") after a sentence starts
        # a paragraph even when the line before it ran to the margin.
        m = re.match(r"^([A-Z][\w'&-]*(?: [A-Za-z][\w'&-]*){0,3}): ", line.text)
        if m and prev.text.endswith('.') and all(
                w[0].isupper() or w in SMALL for w in m.group(1).split()):
            return True
        if (prev.page, prev.col) != (line.page, line.col):
            # Across a column: only a short line ends a paragraph, and we
            # can't measure against the next column's first word. Trust the
            # sentence end when the line stops well short.
            return prev.x1 < self.colmax.get((prev.page, prev.col), 540) - 40
        first = line.text.split()[0]
        room = self.colmax.get((prev.page, prev.col), 540) - prev.x1
        return room > len(first) * 5.6 + 4

    def join(self, a, b):
        m = re.search(r'([A-Za-z]+)-$', a)
        if m and b[:1].islower():
            head = m.group(1)
            tail = re.match(r"[A-Za-z]+", b).group(0)
            whole = (head + tail).lower()
            if whole in self.vocab and (head + '-' + tail).lower() not in self.vocab:
                return a[:-1] + b
            return a + b
        if a.endswith('—') or b.startswith('—'):
            return a + b
        return a + ' ' + b

    def paragraphs(self, lines):
        paras = []
        prev = None
        for l in lines:
            t = l.text
            # A two-column list set as bullets with an arrow glyph from a
            # private-use font slot (the rogue's sneak attack tiers).
            t = re.sub(r'\s*\uf0e0\s*', ': ', t)
            if self.breaks(prev, l) or not paras:
                if t[0] == '•':
                    t = '- ' + t[1:].strip()
                elif t[0] == '◦':
                    t = '  - ' + t[1:].strip()
                paras.append(t)
            else:
                paras[-1] = self.join(paras[-1], t)
            prev = l
        return [re.sub(r'\s+', ' ', p).rstrip() if not p.startswith('  - ')
                else '  - ' + re.sub(r'\s+', ' ', p[4:]).rstrip() for p in paras]

    def text(self, lines):
        return '\n'.join(self.paragraphs(lines))


def make_vocab(lines):
    vocab = set()
    for l in lines:
        for w in re.findall(r"[A-Za-z]+(?:-[A-Za-z]+)*", l.text):
            if not l.text.endswith(w + '-'):
                vocab.add(w.lower())
    return vocab


# ------------------------------------------------------------- features

FEATURE_RE = re.compile(r"^([A-Z][A-Za-z0-9'&,\- ]{0,40}?)([:.])\s+(.*)$")


def feature_start(line, para_break):
    if line.text[0] in '•◦':
        return None
    m = FEATURE_RE.match(line.text)
    if not m:
        return None
    name, sep = m.group(1).strip(), m.group(2)
    words = name.split()
    if name in ('Note', 'Roll', 'Tip') or len(words) > 6:
        return None
    if not all(w[0].isupper() or w[0].isdigit() or w in SMALL or not w[0].isalpha() for w in words):
        return None
    if sep == '.' and not para_break:
        return None
    if sep == ':' and not para_break and line.h < 11.2:
        return None
    return name


def features(lines, prose, kind):
    """Splits a section's lines into features, a feature's name ending at
    the first ":" or "." of its first line."""
    out = []
    prev = None
    for l in lines:
        name = feature_start(l, prose.breaks(prev, l))
        if name:
            rest = l.text[len(name) + 1:].strip()
            out.append({'name': name, 'kind': kind, 'lines': [
                Line(l.page, l.col, l.x0, l.y0, l.x1, l.y1, l.h, rest)]})
        elif out:
            out[-1]['lines'].append(l)
        else:
            raise ValueError('text before the first feature: %r' % l)
        prev = l
    return [{'name': f['name'], 'kind': kind, 'text': prose.text(f['lines'])} for f in out]


# The SRD prints three small tables inside features; their cells come out
# of the PDF as loose lines. Rewritten here as lists, checked against the
# raw cells so a changed SRD fails loudly rather than silently.
TABLES = {
    'Commune': (
        ['1–3', 'You taste a flavor, smell a scent, or feel a', '4–5', '6'],
        'number of d6s equal to your Spellcast trait. Choose one of the results and reference the chart below for the effect.',
        ['- 1-3: You taste a flavor, smell a scent, or feel a sensation relevant to the answer.',
         '- 4-5: You hear sounds or see a vision relevant to the answer.',
         '- 6: You psychically experience a scene relevant to the answer as if you were there.'],
    ),
    'Lunar Phases': (
        ['New', '2–3 Waxing', 'Full', '5–6 Waning +1 to Evasion'],
        'the end of session.',
        ['- 1 (New): Spend a Hope to negate Minor damage.',
         '- 2-3 (Waxing): +2 to damage rolls.',
         '- 4 (Full): +3 to damage thresholds.',
         '- 5-6 (Waning): +1 to Evasion.'],
    ),
}


def fix_tables(feats, raw):
    for f in feats:
        if f['name'] not in TABLES:
            continue
        cells, last, rows = TABLES[f['name']]
        for c in cells:
            if c not in raw:
                raise ValueError('table in %s changed: no %r' % (f['name'], c))
        text = f['text']
        i = text.find(last)
        if i < 0:
            raise ValueError('table in %s: no %r' % (f['name'], last))
        head = text[:i + len(last)]
        # What follows the table: the first paragraph after its last cell.
        after = ''
        if f['name'] == 'Lunar Phases':
            j = text.find('Once per rest')
            after = '\n' + text[j:]
        f['text'] = head + '\n' + '\n'.join(rows) + after


# --------------------------------------------------------------- classes

def sections(lines):
    """(heading, lines) pairs; text before the first heading has none."""
    out = [(None, [])]
    for l in lines:
        if is_heading(l) and not re.match(r'^(DOMAINS|STARTING|CLASS ITEMS) –', l.text):
            out.append((l.text, []))
        else:
            out[-1][1].append(l)
    return out


def parse_classes(lines, prose):
    idx = {}
    for i, l in enumerate(lines):
        if is_heading(l) and l.text in [c.upper() for c in CLASSES] and l.h > 16:
            idx.setdefault(l.text, i)
    starts = sorted(idx.values())
    classes, subclasses = [], []
    for n, s in enumerate(starts):
        end = starts[n + 1] if n + 1 < len(starts) else len(lines)
        c, subs = parse_class(lines[s:end], prose)
        classes.append(c)
        subclasses.extend(subs)
    return classes, subclasses


def field(lines, label):
    """A "LABEL – value" line: the value and the indices of its lines (the
    class items wrap onto the lines up to the next heading)."""
    for i, l in enumerate(lines):
        if l.text.startswith(label + ' –'):
            v = l.text.split('–', 1)[1].strip()
            used = {i}
            if label == 'CLASS ITEMS':
                j = i + 1
                while j < len(lines) and not is_heading(lines[j]):
                    v += ' ' + lines[j].text
                    used.add(j)
                    j += 1
            return v, used
    raise ValueError('no %s' % label)


def bullets(lines, prose):
    return [p[2:] for p in prose.paragraphs(lines) if p.startswith('- ')]


def parse_class(lines, prose):
    name = title(lines[0].text)
    cid = slug(name)
    body = lines[1:]
    doms, u1 = field(body, 'DOMAINS')
    evasion, u2 = field(body, 'STARTING EVASION')
    hp, u3 = field(body, 'STARTING HIT POINTS')
    items, u4 = field(body, 'CLASS ITEMS')
    di = min(u1)
    text = prose.text(body[:di])
    used = u1 | u2 | u3 | u4
    rest = [l for k, l in enumerate(body) if k >= di and k not in used]

    c = {'id': cid, 'name': name, 'text': text,
         'domains': [slug(d.strip()) for d in doms.split('&')],
         'evasion': int(evasion), 'hp': int(hp),
         'items': [i.strip() for i in items.split(' or ')],
         'hope': None, 'features': [], 'subclasses': [],
         'questions': [], 'connections': [], 'suggest': {}}
    subs = []
    names = []
    cur = None
    for head, ls in sections(rest):
        if head is None:
            if [l for l in ls if l.text.strip()]:
                raise ValueError('%s: loose text %r' % (name, ls[:2]))
            continue
        if head.endswith("'S HOPE FEATURE"):
            f = features(ls, prose, 'hope')
            assert len(f) == 1, (name, f)
            c['hope'] = f[0]
        elif head in ('CLASS FEATURE', 'CLASS FEATURES'):
            raw = [l.text for l in ls]
            f = features(ls, prose, 'class')
            fix_tables(f, raw)
            c['features'] = f
        elif head == 'SPHERE OF INFLUENCE EXAMPLES':
            # The warlock's list of patrons' spheres: kept on Patron's Pact.
            words = sorted(l.text for l in ls if re.fullmatch(r'[A-Z][a-z]+', l.text))
            pact = [f for f in c['features'] if f['name'] == "Patron's Pact"]
            pact[0]['text'] += '\nSphere of influence examples: ' + ', '.join(words) + '.'
        elif head.endswith(' SUBCLASSES'):
            m = re.search(r'Choose either the (.+?) or (.+?) subclass', prose.text(ls))
            names = [m.group(1).upper(), m.group(2).upper()]
        elif head in names:
            sname = title(head)
            cur = {'id': slug(sname), 'name': sname, 'class': cid,
                   'text': prose.text(ls), 'spellcast': '',
                   'foundation': [], 'specialization': [], 'mastery': []}
            subs.append(cur)
        elif head == 'SPELLCAST TRAIT':
            t = prose.text(ls).strip().lower()
            assert t in TRAITS, (name, t)
            cur['spellcast'] = t
        elif re.match(r'(FOUNDATION|SPECIALIZATION|MASTERY) FEATURES?$', head):
            kind = head.split()[0].lower()
            raw = [l.text for l in ls]
            f = features(ls, prose, kind)
            fix_tables(f, raw)
            cur[kind] = f
        elif head == 'BACKGROUND QUESTIONS':
            c['questions'] = bullets(ls, prose)
        elif head == 'CONNECTIONS':
            c['connections'] = bullets(ls, prose)
        else:
            # A sidebar after the class (martial stances, beastforms, the
            # ranger's companion): another parser's business.
            if c['connections']:
                break
            raise ValueError('%s: unexpected heading %r' % (name, head))
    if len(subs) != 2 or [s['name'].upper() for s in subs] != names:
        raise ValueError('%s: subclasses %r, expected %r' % (name, [s['name'] for s in subs], names))
    c['subclasses'] = [s['id'] for s in subs]
    return c, subs


# --------------------------------------------------------------- domains

def parse_domains(lines, prose, classes):
    out = []
    i = 0
    heads = [i for i, l in enumerate(lines) if l.h > 16 and l.text in [d.upper() for d in DOMAINS]
             and l.page in (7,)]
    for n, i in enumerate(heads):
        end = heads[n + 1] if n + 1 < len(heads) else None
        body = lines[i + 1:end]
        if end is None:
            body = [l for l in body if l.page == 7]
        text = prose.text(body)
        if not text.endswith('.'):
            text += '.'
        did = slug(lines[i].text)
        said = re.search(r'can be accessed by the (.+) classes', text).group(1)
        said = sorted(slug(w) for w in re.split(r',\s*(?:and\s+)?|\s+and\s+', said) if w)
        have = [c['id'] for c in classes if did in c['domains']]
        if sorted(have) != said:
            raise ValueError('domain %s: text says %r, classes say %r' % (did, said, have))
        out.append({'id': did, 'name': title(lines[i].text), 'text': text, 'classes': have})
    return out


# ----------------------------------------------------------------- cards

def fix_numbers(t):
    """Thresholds the PDF splits inside a number: "13/3 1" (Bare Bones)."""
    return re.sub(r'\b(\d+/\d) (\d)\b', r'\1\2', t)


CARD_RE = re.compile(r'^Level (\d+) (\w+) (Ability|Spell|Grimoire)$')


def parse_cards(lines, prose):
    cards = []
    levels = [i for i, l in enumerate(lines) if CARD_RE.match(l.text)]
    for n, i in enumerate(levels):
        # The name: the capital lines just above.
        j = i - 1
        while j >= 0 and lines[j].text.upper() == lines[j].text and not lines[j].text.endswith(' DOMAIN') \
                and re.search('[A-Z]', lines[j].text) and not CARD_RE.match(lines[j].text):
            j -= 1
        name_lines = lines[j + 1:i]
        # "--FOREST SPRITES": stray dashes in the SRD.
        name = ' '.join(l.text for l in name_lines).strip('- ')
        lv, dom, typ = CARD_RE.match(lines[i].text).groups()
        recall = re.match(r'^Recall Cost: (\d+)$', lines[i + 1].text)
        if not recall:
            raise ValueError('card %s: no recall cost' % name)
        if n + 1 < len(levels):
            k = levels[n + 1] - 1
            while lines[k].text.upper() == lines[k].text and re.search('[A-Z]', lines[k].text):
                k -= 1
            body = lines[i + 2:k + 1]
        else:
            body = lines[i + 2:]
        body = [l for l in body if not l.text.endswith(' DOMAIN') or l.h < 12.5]
        text = fix_numbers(prose.text(body))
        if typ == 'Grimoire':
            # Every paragraph of a grimoire is one of its spells, "Name: ...";
            # a line the PDF broke early within a spell joins its spell.
            paras = []
            for para in text.split('\n'):
                if paras and not re.match(r"^[A-Z][\w' -]{1,30}: ", para):
                    paras[-1] += ' ' + para
                else:
                    paras.append(para)
            text = '\n'.join(paras)
        cards.append({'id': slug(title(name)), 'name': title(name), 'domain': slug(dom),
                      'level': int(lv), 'type': typ.lower(), 'recall': int(recall.group(1)),
                      'text': text, '_lines': name_lines})
    for c in cards:
        del c['_lines']
    return cards


# ------------------------------------------------------------------ main

# -------------------------------------------------------------- sidebars
# The sheets class features point at: the druid's beastforms, the ranger's
# companion, the brawler's martial stances. Each sits after its class.

def block(lines, heading):
    """The lines after a sidebar's heading, up to the next class."""
    i = next(k for k, l in enumerate(lines) if l.text == heading and l.h > 16)
    j = i + 1
    while j < len(lines) and not (lines[j].h > 16 and lines[j].text in [c.upper() for c in CLASSES]):
        j += 1
    return lines[i + 1:j]


def headed_text(lines, prose):
    """Rules text with its headings: a heading leads its first paragraph
    ("Focus. Focus represents..."), two heading lines in a row are one."""
    groups = []  # (heading, lines)
    for l in lines:
        if l.h >= 12 and l.text[0] not in '•◦':
            if groups and not groups[-1][1]:
                groups[-1] = (groups[-1][0] + ' ' + l.text, [])
            else:
                groups.append((l.text, []))
        else:
            if not groups:
                groups.append(('', []))
            groups[-1][1].append(l)
    paras = []
    for head, ls in groups:
        ps = prose.paragraphs(ls)
        if head:
            h = head if head.upper() != head else title(head)
            h = re.sub(r'^Step (\d+)', r'Step \1', h)
            if ps:
                ps[0] = h + '. ' + ps[0] if not ps[0].startswith('- ') else h + '.\n' + ps[0]
            else:
                ps = [h + '.']
        paras.extend(ps)
    return '\n'.join(paras)


def unbullet(lines):
    return [Line(l.page, l.col, l.x0, l.y0, l.x1, l.y1, l.h, l.text[1:].strip())
            if l.text[0] == '•' else l for l in lines]


def parse_stances(lines, prose):
    body = block(lines, 'MARTIAL STANCES')
    k = next(i for i, l in enumerate(body) if l.text == 'STANCE FEATURES')
    feats = []
    tier = 0
    run = []

    def flush():
        if run:
            feats.extend(features(run, prose, 'tier-%d' % tier))

    for l in body[k + 2:]:  # past the heading and "The following section lists..."
        m = re.match(r'^TIER (\d)$', l.text)
        if m:
            flush()
            run = []
            tier = int(m.group(1))
        else:
            run.append(l)
    flush()
    return {'id': 'brawler-martial-stances', 'class': 'brawler', 'name': 'Martial Stances',
            'text': headed_text(body[:k], prose), 'features': feats}


def parse_companion(lines, prose):
    body = block(lines, 'RANGER COMPANION')
    k = next(i for i, l in enumerate(body) if l.text == 'LEVELING UP YOUR')
    opts = [l for l in body[k + 2:] if l.text[0] == '•' or l.x0 > body[k].x0 + 10]
    intro = [l for l in body[k + 2:] if l not in opts]
    text = headed_text(body[:k], prose)
    text += '\nLeveling Up Your Companion. ' + prose.text(intro)
    return {'id': 'ranger-companion', 'class': 'ranger', 'name': 'Ranger Companion',
            'text': text, 'features': features(unbullet(opts), prose, 'level-up')}


ATTACK_RE = re.compile(r'^(?:(Melee|Very Close|Close|Far|Very Far) (\w+)|(\w+) (Melee|Very Close|Close|Far|Very Far))'
                       r' (d\d+(?:\+\d+)?) (phy|mag)$')


def parse_beastforms(lines, prose):
    body = block(lines, 'BEASTFORM OPTIONS')
    k = next(i for i, l in enumerate(body) if re.match(r'^TIER \d$', l.text))
    rules = headed_text(body[:k], prose)
    forms = []
    tier = 0
    cur = None
    for l in body[k:]:
        m = re.match(r'^TIER (\d)$', l.text)
        if m:
            tier = int(m.group(1))
            continue
        if is_heading(l):
            cur = {'name': title(l.text), 'tier': tier, 'lines': []}
            forms.append(cur)
            continue
        cur['lines'].append(l)
    out = []
    for f in forms:
        ls = f['lines']
        ex = re.fullmatch(r'\((.+)\)', ls[0].text)
        if not ex:
            raise ValueError('beastform %s: no examples' % f['name'])
        b = {'id': slug(f['name']), 'name': f['name'], 'tier': f['tier'], 'examples': ex.group(1),
             'trait': '', 'bonus': 0, 'evasion': 0, 'range': '', 'damage': '',
             'advantages': [], 'features': []}
        rest = ls[1:]
        st = re.fullmatch(r'(\w+) \+(\d+) \| Evasion \+(\d+)', rest[0].text) if rest else None
        if st:
            atk = ATTACK_RE.match(rest[1].text)
            if not atk:
                raise ValueError('beastform %s: attack %r' % (f['name'], rest[1].text))
            rng = atk.group(1) or atk.group(4)
            trait = (atk.group(2) or atk.group(3)).lower()
            if trait != st.group(1).lower() or trait not in TRAITS:
                raise ValueError('beastform %s: trait %r vs %r' % (f['name'], trait, st.group(1)))
            b.update(trait=trait, bonus=int(st.group(2)), evasion=int(st.group(3)), range=rng,
                     damage=atk.group(5) + ' ' + atk.group(6))
            rest = rest[2:]
        if rest and rest[0].text.startswith('Gain advantage on:'):
            b['advantages'] = [w.strip() for w in rest[0].text.split(':', 1)[1].split(',')]
            rest = rest[1:]
        b['features'] = features(rest, prose, 'beastform')
        out.append(b)
    return rules, out


def parse_sidebars(pdf_path):
    cl = page_lines(pdf_path, *CLASS_PAGES)
    prose = Prose(cl, make_vocab(cl))
    rules, forms = parse_beastforms(cl, prose)
    sidebars = [
        {'id': 'druid-beastforms', 'class': 'druid', 'name': 'Beastform Options',
         'text': rules, 'features': []},
        parse_companion(cl, prose),
        parse_stances(cl, prose),
    ]
    return {'beastforms': forms, 'sidebars': sidebars}


def parse(pdf_path):
    cl = page_lines(pdf_path, *CLASS_PAGES)
    cd = page_lines(pdf_path, *CARD_PAGES)
    # Appendix furniture above the first card.
    cd = [l for l in cd if not (l.page == 206 and l.y0 < 120)]
    vocab = make_vocab(cl + cd)
    prose = Prose(cl + cd, vocab)
    first = next(i for i, l in enumerate(cl) if l.text == 'ASSASSIN' and l.h > 16)
    classes, subclasses = parse_classes(cl[first:], prose)
    domains = parse_domains(cl[:first], prose, classes)
    cards = parse_cards(cd, prose)
    for c in cards:
        if c['domain'] not in [d['id'] for d in domains]:
            raise ValueError('card %s: domain %s' % (c['name'], c['domain']))
    return {'classes': classes, 'subclasses': subclasses, 'domains': domains, 'cards': cards}


# ------------------------------------------------------------------ yaml
# No PyYAML here: a small emitter for what we write (maps, lists, strings,
# ints). Strings always quoted or block literals, so nothing reads as a
# number, a bool or a null.

def yq(s):
    return '"' + s.replace('\\', '\\\\').replace('"', '\\"') + '"'


def yscalar(v, indent):
    if isinstance(v, bool):
        return 'true' if v else 'false'
    if isinstance(v, int):
        return str(v)
    if '\n' in v:
        pad = ' ' * (indent + 2)
        return '|-\n' + '\n'.join(pad + ln if ln else '' for ln in v.split('\n'))
    return yq(v)


def yvalue(key, v, indent):
    pad = ' ' * indent
    if isinstance(v, dict):
        if not v:
            return pad + key + ': {}\n'
        return pad + key + ':\n' + ymap(v, indent + 2)
    if isinstance(v, list):
        if not v:
            return pad + key + ': []\n'
        return pad + key + ':\n' + ylist(v, indent)
    return pad + key + ': ' + yscalar(v, indent) + '\n'


def ymap(d, indent):
    return ''.join(yvalue(k, v, indent) for k, v in d.items())


def ylist(xs, indent):
    pad = ' ' * indent
    out = ''
    for x in xs:
        if isinstance(x, dict):
            body = ymap(x, indent + 2)
            out += pad + '- ' + body[indent + 2:]
        else:
            out += pad + '- ' + yscalar(x, indent + 2) + '\n'
    return out


def ydump(doc):
    return ymap(doc, 0)


HEADER = ('# Generated by tools/daggerheart/gen_srd.py from the Daggerheart SRD 2.0,\n'
          '# Public Game Content under the Darrington Press Community Gaming License.\n'
          '# Do not hand edit: change the generator and run it again.\n')


def write(data, outdir):
    os.makedirs(outdir, exist_ok=True)
    with open(os.path.join(outdir, 'classes.yaml'), 'w') as f:
        f.write(HEADER)
        f.write(ydump({'classes': data['classes'], 'subclasses': data['subclasses'],
                              'domains': data['domains']}))
    with open(os.path.join(outdir, 'cards.yaml'), 'w') as f:
        f.write(HEADER)
        f.write(ydump({'cards': data['cards']}))
    with open(os.path.join(outdir, 'sidebars.yaml'), 'w') as f:
        f.write(HEADER)
        f.write(ydump(data['sidebars']))


if __name__ == '__main__':
    if len(sys.argv) != 3:
        sys.exit('usage: parse_classes.py SRD.pdf OUTDIR')
    data = parse(sys.argv[1])
    data['sidebars'] = parse_sidebars(sys.argv[1])
    write(data, sys.argv[2])
