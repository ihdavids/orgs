package ledger

// Receipts and statements kept beside the books. Three ways a document is
// tied to the journal, all read:
//
//   - beancount's `2026-12-03 document Assets:Bank:Chequing "statements/dec.pdf"`;
//   - a `document:` (or `receipt:`, `statement:`) metadata line on a
//     transaction, in any dialect;
//   - a file in the documents folder named the way Fava files them,
//     `<folder>/Assets/Bank/Chequing/2026-12-03.dec.pdf`.
//
// Attaching one copies it into that folder under that name and writes the
// metadata line on the transaction, so the link is in the text.

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// DocumentKeys are the metadata keys that name a document on a transaction.
var DocumentKeys = []string{"document", "receipt", "statement", "invoice-file"}

// Document is one document the journal knows of.
type Document struct {
	Date    string
	Account string `json:",omitempty"`
	Path    string // absolute
	Name    string // the file's own name
	// directive, meta or folder.
	From string
	// The kind: receipt, statement, invoice-file or document (the meta key
	// that names it, without -2; a directive or a folder file is a
	// statement or receipt when its name says so, else document).
	Key string
	// Where it is named: the directive's or transaction's line.
	File  string `json:",omitempty"`
	Line  int    `json:",omitempty"`
	Payee string `json:",omitempty"`
	// Present on disk.
	Exists bool
}

// DocumentsRoot is the folder documents are kept in: beancount's
// `option "documents"` (relative to the main file), else the configured
// fallback (relative to the main file's directory when not absolute).
func DocumentsRoot(j *Journal, mainFile, fallback string) string {
	dir := filepath.Dir(mainFile)
	root := ""
	if j != nil {
		root = strings.Split(j.Options["documents"], ",")[0]
	}
	if root == "" {
		root = fallback
	}
	if root == "" {
		root = "documents"
	}
	if !filepath.IsAbs(root) {
		root = filepath.Join(dir, root)
	}
	return filepath.Clean(root)
}

// A beancount metadata line: a lower-case key (an account starts upper).
var beanMetaLineRe = regexp.MustCompile(`^[a-z][A-Za-z0-9_-]*:\s`)

var docNameRe = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})[.\-_ ](.+)$`)

// DocumentPath is where a document for account on day d is filed under
// root: the account's parts as folders, the day leading the name.
func DocumentPath(root, account string, d time.Time, name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == ':' || r < 32 {
			return '-'
		}
		return r
	}, name)
	if m := docNameRe.FindStringSubmatch(name); m != nil {
		name = m[2]
	}
	parts := append([]string{root}, strings.Split(account, ":")...)
	return filepath.Join(append(parts, d.Format("2006-01-02")+"."+name)...)
}

func docAbs(p, relTo string) string {
	p = strings.Trim(strings.TrimSpace(p), `"`)
	if p == "" {
		return ""
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(filepath.Dir(relTo), p)
	}
	return filepath.Clean(p)
}

func docExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// Documents is every document the journal names, and every file in the
// documents folder filed under an account the journal has, newest first.
// account, when given, keeps those of it and its subaccounts.
func (j *Journal) Documents(root, account string) []Document {
	seen := map[string]bool{}
	out := []Document{}
	keep := func(a string) bool {
		return account == "" || a == account || strings.HasPrefix(a, account+":")
	}
	add := func(d Document) {
		if d.Path == "" || seen[d.Path] || !keep(d.Account) {
			return
		}
		seen[d.Path] = true
		d.Name = filepath.Base(d.Path)
		d.Exists = docExists(d.Path)
		if d.Key == "" {
			d.Key = guessDocKey(d.Name, d.Account)
		}
		out = append(out, d)
	}
	for _, d := range j.Directives {
		if d.Kind == "document" && len(d.Args) > 0 {
			add(Document{Date: d.Date.Format("2006-01-02"), Account: d.Account, Path: docAbs(unquote(d.Args[0]), d.File), From: "directive", File: d.File, Line: d.Line})
		}
	}
	for _, t := range j.Transactions {
		if t.Synthetic {
			continue
		}
		for _, k := range DocumentKeys {
			// receipt, then receipt-2, receipt-3…: a transaction may keep
			// several (beancount allows a key only once).
			for n := 1; ; n++ {
				key := DocumentKeyN(k, n)
				v := t.Tags[key]
				if v == "" {
					if n == 1 {
						continue
					}
					break
				}
				acct := DocumentAccount(t)
				add(Document{Date: t.Date.Format("2006-01-02"), Account: acct, Path: docAbs(v, t.File), From: "meta", Key: k, File: t.File, Line: t.Line, Payee: t.Payee})
				if n > 50 {
					break
				}
			}
		}
	}
	if root != "" {
		known := map[string]bool{}
		for _, a := range j.Accounts {
			known[a] = true
		}
		for _, t := range j.Transactions {
			for _, p := range t.Postings {
				known[p.Account] = true
			}
		}
		filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() {
				return nil
			}
			m := docNameRe.FindStringSubmatch(info.Name())
			if m == nil {
				return nil
			}
			rel, err := filepath.Rel(root, filepath.Dir(p))
			if err != nil || rel == "." {
				return nil
			}
			acct := strings.ReplaceAll(filepath.ToSlash(rel), "/", ":")
			if !known[acct] {
				return nil
			}
			add(Document{Date: m[1], Account: acct, Path: p, From: "folder"})
			return nil
		})
	}
	sort.SliceStable(out, func(a, b int) bool {
		if out[a].Date != out[b].Date {
			return out[a].Date > out[b].Date
		}
		return out[a].Path < out[b].Path
	})
	return out
}

// DocumentAccount is the account a transaction's document is filed and
// listed under: the expense or income it is about, else its first account.
func DocumentAccount(t *Transaction) string {
	for _, p := range t.Postings {
		if strings.HasPrefix(p.Account, "Expenses") || strings.HasPrefix(p.Account, "Income") {
			return p.Account
		}
	}
	if len(t.Postings) > 0 {
		return t.Postings[0].Account
	}
	return ""
}

// AddMeta writes a `key: value` metadata line into the transaction whose
// header is on line ln (from 1) of lines, after its header and any
// metadata already under it, in the file's own style; a key the
// transaction already has gets its value replaced. The lines that change
// are the only ones touched.
func AddMeta(lines []string, ln int, key, value string, l Layout) []string {
	if ln < 1 || ln > len(lines) {
		return lines
	}
	ml := metaLine(l, key, value)
	at := ln // insert after this index (0-based: after the header)
	keyRe := regexp.MustCompile(`^\s+(?:;\s*)?` + regexp.QuoteMeta(cleanWord(key)) + `:\s`)
	for i := ln; i < len(lines); i++ {
		s := lines[i]
		if strings.TrimSpace(s) == "" || !indented(s) {
			break
		}
		if keyRe.MatchString(s) {
			out := append([]string{}, lines...)
			out[i] = leadingSpace(s) + strings.TrimLeft(ml, " \t")
			return out
		}
		t := strings.TrimSpace(s)
		isMeta := strings.HasPrefix(t, ";") || (l.Dialect == "beancount" && beanMetaLineRe.MatchString(t))
		if !isMeta {
			break
		}
		at = i + 1
	}
	out := make([]string, 0, len(lines)+1)
	out = append(out, lines[:at]...)
	out = append(out, ml)
	return append(out, lines[at:]...)
}

func leadingSpace(s string) string {
	return s[:len(s)-len(strings.TrimLeft(s, " \t"))]
}

// DocumentKeyN is the nth key of a kind: receipt, receipt-2, receipt-3.
func DocumentKeyN(key string, n int) string {
	if n <= 1 {
		return key
	}
	return fmt.Sprintf("%s-%d", key, n)
}

// FreeDocumentKey is the key a new document of this kind takes on t: the
// first of key, key-2, … it does not use, or the one already naming path.
func FreeDocumentKey(t *Transaction, key, path string) string {
	for n := 1; n < 100; n++ {
		k := DocumentKeyN(key, n)
		if v := t.Tags[k]; v == "" || v == path {
			return k
		}
	}
	return key
}

// guessDocKey is the kind of a document nothing names: by its name, then
// by its type (a photo is a receipt), then by the account (an asset or
// liability's paper is a statement).
func guessDocKey(name, account string) string {
	n := strings.ToLower(name)
	switch {
	case strings.Contains(n, "statement") || strings.Contains(n, "stmt") || strings.Contains(n, "estatement"):
		return "statement"
	case strings.Contains(n, "receipt") || strings.Contains(n, "rcpt"):
		return "receipt"
	case strings.Contains(n, "invoice") || strings.Contains(n, "inv-"):
		return "invoice-file"
	}
	switch strings.ToLower(filepath.Ext(n)) {
	case ".jpg", ".jpeg", ".png", ".heic", ".heif", ".webp":
		return "receipt"
	}
	if strings.HasPrefix(account, "Assets") || strings.HasPrefix(account, "Liabilities") {
		return "statement"
	}
	return "document"
}
