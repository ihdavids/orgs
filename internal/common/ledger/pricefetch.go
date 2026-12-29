package ledger

// Price fetching: the closing prices of what a journal holds, from public
// services, as P (or beancount price) lines to add to it.
//
// Privacy - nothing personal leaves the machine:
//
//   - Fetching is opt-in. A source does nothing unless it is configured
//     (PriceFetchConfig.Sources holds only the ones a person set up); there
//     is no default source and nothing here runs on its own. A commodity
//     with no source configured for it is listed as unmapped, not guessed.
//   - A request carries only a public symbol or currency pair (VTI,
//     bitcoin, EUR/USD), the quote currency and a date range. Never an
//     account name, amount, quantity held, file path, payee or any other
//     part of the journal: a PriceRequest has no field that could hold one.
//   - Requests send no identifying headers: User-Agent is the generic
//     "orgs", with no email, hostname or version; no cookies are kept, and
//     a redirect to another host is refused (a key must not follow it).
//   - API keys come only from the values passed in (the server's config or
//     keyring). They are never logged, and every error a source returns has
//     them replaced by "REDACTED" (Go's url.Error quotes the whole url,
//     query and key included).
//   - Tests use httptest servers only, never the real network.
//   - Nothing is uploaded or published anywhere: fetched prices are
//     returned to the caller, which decides whether to write them to the
//     person's own journal.
//
// The sources: the ECB's euro reference rates (the daily and the 90-day
// XML), Yahoo Finance's chart JSON, Alpha Vantage (TIME_SERIES_DAILY and
// FX_DAILY, with a key) and CoinGecko's market chart. Each takes a base url
// and an *http.Client, so a test points it at an httptest server.
//
// Which commodity is fetched from where: PriceFetchConfig.Symbols
// (commodity → spec), else a beancount commodity directive's price
// metadata. A spec is ledger style "yahoo:VTI", beancount style
// "USD:yahoo/VTI" (the quote currency first; "^" before the symbol
// inverts the rate), or several, comma separated, the first configured
// source winning. The ledger reader does not keep a ledger `commodity`
// directive's comments, so for ledger files the map is the way.

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The public services, used when a configured source gives no base url.
const (
	ECBURL          = "https://www.ecb.europa.eu"
	YahooURL        = "https://query1.finance.yahoo.com"
	AlphaVantageURL = "https://www.alphavantage.co"
	CoinGeckoURL    = "https://api.coingecko.com"
)

const pfUserAgent = "orgs"

// pfMaxBody is the most a response may be: the ECB's 90 days are ~40 KB,
// ten years of Yahoo closes under 1 MB.
const pfMaxBody = 16 << 20

// PriceRequest is everything a source is told: what to price, in what, over
// which days.
type PriceRequest struct {
	// What the source calls it: VTI, bitcoin, EUR, or EUR/USD for an
	// exchange rate.
	Symbol string
	// The currency to price it in (USD); some sources say their own.
	Quote string
	// The days, both included.
	From, To time.Time
}

// PriceSource fetches closing prices. The Price's Commodity is the
// request's Symbol; FetchPrices renames it to the journal's commodity.
type PriceSource interface {
	Name() string
	Fetch(ctx context.Context, r PriceRequest) ([]Price, error)
}

// PriceSourceConfig is one source as a person configures it.
type PriceSourceConfig struct {
	Name    string // yahoo, ecb, alphavantage, coingecko
	BaseURL string // "" = the public service
	APIKey  string // alphavantage needs one; coingecko takes a demo key
}

// NewPriceSource makes a configured source. client nil is a plain client
// with a 30 second timeout.
func NewPriceSource(c PriceSourceConfig, client *http.Client) (PriceSource, error) {
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	base := strings.TrimRight(c.BaseURL, "/")
	pick := func(def string) string {
		if base == "" {
			return def
		}
		return base
	}
	switch pfSourceName(c.Name) {
	case "ecb":
		return &ECBSource{BaseURL: pick(ECBURL), Client: client}, nil
	case "yahoo":
		return &YahooSource{BaseURL: pick(YahooURL), Client: client}, nil
	case "alphavantage":
		if c.APIKey == "" {
			return nil, fmt.Errorf("alphavantage needs an api key")
		}
		return &AlphaVantageSource{BaseURL: pick(AlphaVantageURL), Client: client, APIKey: c.APIKey}, nil
	case "coingecko":
		return &CoinGeckoSource{BaseURL: pick(CoinGeckoURL), Client: client, APIKey: c.APIKey}, nil
	}
	return nil, fmt.Errorf("no price source %q: it is yahoo, ecb, alphavantage or coingecko", c.Name)
}

// pfSourceName is a source's name from beancount's (beanprice.yahoo,
// ecbrates) or ours.
func pfSourceName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimPrefix(s, "beanprice.")
	switch s {
	case "ecb", "ecbrates", "eurofxref":
		return "ecb"
	case "yahoo", "yahoofinance", "yahoo_finance":
		return "yahoo"
	case "alphavantage", "alpha_vantage", "av":
		return "alphavantage"
	case "coingecko", "gecko":
		return "coingecko"
	}
	return s
}

// ---------------------------------------------------------------------------
// HTTP, and keeping keys out of errors
// ---------------------------------------------------------------------------

// pfRedact takes every secret out of a message.
func pfRedact(msg string, secrets ...string) string {
	for _, s := range secrets {
		if s == "" {
			continue
		}
		msg = strings.ReplaceAll(msg, s, "REDACTED")
		msg = strings.ReplaceAll(msg, url.QueryEscape(s), "REDACTED")
	}
	return msg
}

type pfError struct{ msg string }

func (e *pfError) Error() string { return e.msg }

func pfErr(secrets []string, format string, args ...interface{}) error {
	return &pfError{pfRedact(fmt.Sprintf(format, args...), secrets...)}
}

// pfGet fetches a url with no identifying headers; errors name the host,
// never the query, and have the secrets taken out.
func pfGet(ctx context.Context, client *http.Client, source, u string, header map[string]string, secrets ...string) ([]byte, error) {
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, pfErr(secrets, "%s: %v", source, err)
	}
	req.Header.Set("User-Agent", pfUserAgent)
	req.Header.Set("Accept", "application/json, application/xml, text/xml")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	// A copy of the client with no cookie jar, refusing a redirect to
	// another host: a key in a header or the query must not follow one.
	c := *client
	c.Jar = nil
	c.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return fmt.Errorf("too many redirects")
		}
		if next.URL.Host != req.URL.Host {
			return fmt.Errorf("refused a redirect to %s", next.URL.Host)
		}
		return nil
	}
	resp, err := c.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, pfErr(secrets, "%s (%s): %v", source, req.URL.Host, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, pfMaxBody))
	if err != nil {
		return nil, pfErr(secrets, "%s (%s): %v", source, req.URL.Host, err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, pfErr(secrets, "%s (%s): HTTP %d", source, req.URL.Host, resp.StatusCode)
	}
	return body, nil
}

func pfDay(t time.Time) time.Time { return day(t.Year(), t.Month(), t.Day()) }

func pfWithin(d time.Time, r PriceRequest) bool {
	return !d.Before(pfDay(r.From)) && !d.After(pfDay(r.To))
}

// pfRat is an exact number from a decimal string.
func pfRat(s string) (*big.Rat, bool) {
	q, ok := new(big.Rat).SetString(strings.TrimSpace(s))
	if !ok || q.Sign() <= 0 {
		return nil, false
	}
	return q, true
}

func pfNow(now func() time.Time) time.Time {
	if now != nil {
		return now()
	}
	return time.Now()
}

// ---------------------------------------------------------------------------
// The ECB's euro reference rates
// ---------------------------------------------------------------------------

// ECBSource is the European Central Bank's daily euro reference rates: any
// of its ~30 currencies in any other (through the euro). The daily file
// for a one day request, the last 90 days' for a range.
type ECBSource struct {
	BaseURL string
	Client  *http.Client
	mu      sync.Mutex
	cache   map[string]map[time.Time]map[string]*big.Rat
}

func (s *ECBSource) Name() string { return "ecb" }

type pfECBDoc struct {
	Cube struct {
		Days []struct {
			Time  string `xml:"time,attr"`
			Rates []struct {
				Currency string `xml:"currency,attr"`
				Rate     string `xml:"rate,attr"`
			} `xml:"Cube"`
		} `xml:"Cube"`
	} `xml:"Cube"`
}

func (s *ECBSource) rates(ctx context.Context, path string) (map[time.Time]map[string]*big.Rat, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r, ok := s.cache[path]; ok {
		return r, nil
	}
	body, err := pfGet(ctx, s.Client, "ecb", strings.TrimRight(s.BaseURL, "/")+path, nil)
	if err != nil {
		return nil, err
	}
	var doc pfECBDoc
	if err := xml.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("ecb: could not read the rates: %v", err)
	}
	out := map[time.Time]map[string]*big.Rat{}
	for _, d := range doc.Cube.Days {
		t, err := time.Parse("2006-01-02", d.Time)
		if err != nil {
			continue
		}
		m := map[string]*big.Rat{"EUR": big.NewRat(1, 1)}
		for _, r := range d.Rates {
			if q, ok := pfRat(r.Rate); ok {
				m[strings.ToUpper(r.Currency)] = q
			}
		}
		out[t] = m
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("ecb: no rates in the answer")
	}
	if s.cache == nil {
		s.cache = map[string]map[time.Time]map[string]*big.Rat{}
	}
	s.cache[path] = out
	return out, nil
}

// Fetch prices Symbol (a currency, or FROM/TO) in Quote: the ECB's rate is
// euros to each, so USD in CAD is CAD's rate over USD's.
func (s *ECBSource) Fetch(ctx context.Context, r PriceRequest) ([]Price, error) {
	from, to := strings.ToUpper(r.Symbol), strings.ToUpper(r.Quote)
	if a, b, ok := strings.Cut(from, "/"); ok {
		from, to = a, b
	}
	if from == "" || to == "" {
		return nil, fmt.Errorf("ecb: say which currency in which (EUR in USD)")
	}
	path := "/stats/eurofxref/eurofxref-hist-90d.xml"
	if pfDay(r.From).Equal(pfDay(r.To)) {
		path = "/stats/eurofxref/eurofxref-daily.xml"
	}
	days, err := s.rates(ctx, path)
	if err != nil {
		return nil, err
	}
	out := []Price{}
	for d, m := range days {
		if !pfWithin(d, r) {
			continue
		}
		rf, rt := m[from], m[to]
		if rf == nil || rt == nil {
			continue
		}
		out = append(out, Price{Date: d, Commodity: from, Price: Amount{to, new(big.Rat).Quo(rt, rf)}})
	}
	if len(out) == 0 && len(days) > 0 {
		known := false
		for _, m := range days {
			if m[from] != nil && m[to] != nil {
				known = true
			}
		}
		if !known {
			return nil, fmt.Errorf("ecb: no rate for %s in %s", from, to)
		}
	}
	pfSortPrices(out)
	return out, nil
}

// ---------------------------------------------------------------------------
// Yahoo Finance
// ---------------------------------------------------------------------------

// YahooSource is Yahoo Finance's chart api: daily closes of shares, funds,
// indices and currency pairs (EURUSD=X), in the currency Yahoo says.
type YahooSource struct {
	BaseURL string
	Client  *http.Client
	Now     func() time.Time // for the range asked for; nil is the clock
}

func (s *YahooSource) Name() string { return "yahoo" }

type pfYahooDoc struct {
	Chart struct {
		Result []struct {
			Meta struct {
				Currency  string `json:"currency"`
				Symbol    string `json:"symbol"`
				GmtOffset int64  `json:"gmtoffset"`
			} `json:"meta"`
			Timestamp  []int64 `json:"timestamp"`
			Indicators struct {
				Quote []struct {
					Close []*float64 `json:"close"`
				} `json:"quote"`
			} `json:"indicators"`
		} `json:"result"`
		Error *struct {
			Code        string `json:"code"`
			Description string `json:"description"`
		} `json:"error"`
	} `json:"chart"`
}

// pfYahooRange is the shortest of Yahoo's ranges reaching back to from.
func pfYahooRange(now, from time.Time) string {
	days := int(pfDay(now).Sub(pfDay(from)).Hours()/24) + 1
	for _, r := range []struct {
		name string
		days int
	}{{"5d", 5}, {"1mo", 28}, {"3mo", 89}, {"6mo", 181}, {"1y", 365}, {"2y", 730}, {"5y", 1826}, {"10y", 3652}} {
		if days <= r.days {
			return r.name
		}
	}
	return "max"
}

// Yahoo quotes some markets in hundredths: pence, cents, agorot.
var pfMinorUnits = map[string]string{"GBp": "GBP", "GBX": "GBP", "ZAc": "ZAR", "ILA": "ILS"}

func (s *YahooSource) Fetch(ctx context.Context, r PriceRequest) ([]Price, error) {
	if r.Symbol == "" {
		return nil, fmt.Errorf("yahoo: no symbol")
	}
	u := fmt.Sprintf("%s/v8/finance/chart/%s?range=%s&interval=1d", strings.TrimRight(s.BaseURL, "/"),
		url.PathEscape(r.Symbol), pfYahooRange(pfNow(s.Now), r.From))
	body, err := pfGet(ctx, s.Client, "yahoo", u, nil)
	if err != nil {
		return nil, err
	}
	var doc pfYahooDoc
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("yahoo: could not read the answer: %v", err)
	}
	if doc.Chart.Error != nil {
		return nil, fmt.Errorf("yahoo: %s: %s", r.Symbol, doc.Chart.Error.Description)
	}
	if len(doc.Chart.Result) == 0 {
		return nil, fmt.Errorf("yahoo: nothing for %s", r.Symbol)
	}
	res := doc.Chart.Result[0]
	cur := res.Meta.Currency
	div := big.NewRat(1, 1)
	if major, ok := pfMinorUnits[cur]; ok {
		cur, div = major, big.NewRat(100, 1)
	}
	if cur == "" {
		cur = r.Quote
	}
	cur = strings.ToUpper(cur)
	if cur == "" {
		return nil, fmt.Errorf("yahoo: %s has no currency", r.Symbol)
	}
	var closes []*float64
	if len(res.Indicators.Quote) > 0 {
		closes = res.Indicators.Quote[0].Close
	}
	byDay := map[time.Time]*big.Rat{}
	for i, ts := range res.Timestamp {
		if i >= len(closes) || closes[i] == nil || *closes[i] <= 0 {
			continue
		}
		d := pfDay(time.Unix(ts+res.Meta.GmtOffset, 0).UTC())
		if !pfWithin(d, r) {
			continue
		}
		// Yahoo's numbers are single precision underneath: 290.15 comes as
		// 290.1499938964844.
		q, ok := pfRat(strconv.FormatFloat(float64(float32(*closes[i])), 'f', -1, 32))
		if !ok {
			continue
		}
		byDay[d] = q.Quo(q, div)
	}
	out := []Price{}
	for d, q := range byDay {
		out = append(out, Price{Date: d, Commodity: r.Symbol, Price: Amount{cur, q}})
	}
	pfSortPrices(out)
	return out, nil
}

// ---------------------------------------------------------------------------
// Alpha Vantage
// ---------------------------------------------------------------------------

// AlphaVantageSource is Alpha Vantage's daily series: TIME_SERIES_DAILY for
// a share (priced in the request's Quote, as Alpha Vantage does not say),
// FX_DAILY for a Symbol written FROM/TO.
type AlphaVantageSource struct {
	BaseURL string
	Client  *http.Client
	APIKey  string
	Now     func() time.Time // compact (100 days) or full; nil is the clock
}

func (s *AlphaVantageSource) Name() string { return "alphavantage" }

func (s *AlphaVantageSource) Fetch(ctx context.Context, r PriceRequest) ([]Price, error) {
	if s.APIKey == "" {
		return nil, fmt.Errorf("alphavantage: no api key configured")
	}
	size := "compact"
	if pfDay(pfNow(s.Now)).Sub(pfDay(r.From)) > 95*24*time.Hour {
		size = "full"
	}
	q := url.Values{}
	com, quote := r.Symbol, strings.ToUpper(r.Quote)
	seriesKey := "Time Series (Daily)"
	if a, b, ok := strings.Cut(r.Symbol, "/"); ok {
		q.Set("function", "FX_DAILY")
		q.Set("from_symbol", strings.ToUpper(a))
		q.Set("to_symbol", strings.ToUpper(b))
		com, quote = strings.ToUpper(a), strings.ToUpper(b)
		seriesKey = "Time Series FX (Daily)"
	} else {
		q.Set("function", "TIME_SERIES_DAILY")
		q.Set("symbol", r.Symbol)
	}
	if quote == "" {
		return nil, fmt.Errorf("alphavantage: say which currency %s is priced in", r.Symbol)
	}
	q.Set("outputsize", size)
	q.Set("apikey", s.APIKey)
	body, err := pfGet(ctx, s.Client, "alphavantage", strings.TrimRight(s.BaseURL, "/")+"/query?"+q.Encode(), nil, s.APIKey)
	if err != nil {
		return nil, err
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("alphavantage: could not read the answer: %v", err)
	}
	for _, k := range []string{"Error Message", "Note", "Information"} {
		if raw, ok := doc[k]; ok {
			var msg string
			_ = json.Unmarshal(raw, &msg)
			return nil, pfErr([]string{s.APIKey}, "alphavantage: %s", msg)
		}
	}
	raw, ok := doc[seriesKey]
	if !ok {
		return nil, fmt.Errorf("alphavantage: no daily series for %s", r.Symbol)
	}
	var series map[string]map[string]string
	if err := json.Unmarshal(raw, &series); err != nil {
		return nil, fmt.Errorf("alphavantage: could not read the series: %v", err)
	}
	out := []Price{}
	for ds, row := range series {
		d, err := time.Parse("2006-01-02", ds)
		if err != nil || !pfWithin(d, r) {
			continue
		}
		if v, ok := pfRat(row["4. close"]); ok {
			out = append(out, Price{Date: d, Commodity: com, Price: Amount{quote, v}})
		}
	}
	pfSortPrices(out)
	return out, nil
}

// ---------------------------------------------------------------------------
// CoinGecko
// ---------------------------------------------------------------------------

// CoinGeckoSource is CoinGecko's market chart: a coin by its id (bitcoin,
// ethereum) in a currency, the day's last price each day.
type CoinGeckoSource struct {
	BaseURL string
	Client  *http.Client
	APIKey  string           // a demo key, sent as x-cg-demo-api-key; "" sends none
	Now     func() time.Time // for how many days back to ask; nil is the clock
}

func (s *CoinGeckoSource) Name() string { return "coingecko" }

func (s *CoinGeckoSource) Fetch(ctx context.Context, r PriceRequest) ([]Price, error) {
	if r.Symbol == "" || r.Quote == "" {
		return nil, fmt.Errorf("coingecko: say which coin in which currency (bitcoin in USD)")
	}
	days := int(pfDay(pfNow(s.Now)).Sub(pfDay(r.From)).Hours()/24) + 1
	if days < 1 {
		days = 1
	}
	q := url.Values{}
	q.Set("vs_currency", strings.ToLower(r.Quote))
	q.Set("days", strconv.Itoa(days))
	q.Set("interval", "daily")
	u := fmt.Sprintf("%s/api/v3/coins/%s/market_chart?%s", strings.TrimRight(s.BaseURL, "/"), url.PathEscape(strings.ToLower(r.Symbol)), q.Encode())
	var hdr map[string]string
	if s.APIKey != "" {
		hdr = map[string]string{"x-cg-demo-api-key": s.APIKey}
	}
	body, err := pfGet(ctx, s.Client, "coingecko", u, hdr, s.APIKey)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Prices [][2]float64 `json:"prices"`
		Error  string       `json:"error"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("coingecko: could not read the answer: %v", err)
	}
	if doc.Error != "" {
		return nil, pfErr([]string{s.APIKey}, "coingecko: %s", doc.Error)
	}
	type last struct {
		ms int64
		q  *big.Rat
	}
	byDay := map[time.Time]last{}
	for _, p := range doc.Prices {
		ms := int64(p[0])
		d := pfDay(time.UnixMilli(ms).UTC())
		if !pfWithin(d, r) || p[1] <= 0 {
			continue
		}
		q, ok := pfRat(strconv.FormatFloat(p[1], 'f', 8, 64))
		if !ok {
			continue
		}
		if have, ok := byDay[d]; !ok || ms > have.ms {
			byDay[d] = last{ms, q}
		}
	}
	quote := strings.ToUpper(r.Quote)
	out := []Price{}
	for d, l := range byDay {
		out = append(out, Price{Date: d, Commodity: r.Symbol, Price: Amount{quote, l.q}})
	}
	pfSortPrices(out)
	return out, nil
}

func pfSortPrices(ps []Price) {
	sort.SliceStable(ps, func(a, b int) bool {
		if !ps[a].Date.Equal(ps[b].Date) {
			return ps[a].Date.Before(ps[b].Date)
		}
		return ps[a].Commodity < ps[b].Commodity
	})
}

// ---------------------------------------------------------------------------
// What to fetch, and fetching it
// ---------------------------------------------------------------------------

// PriceNeed is one commodity to fetch: the journal's name for it, where
// from, the source's name for it, and in what.
type PriceNeed struct {
	Commodity string
	Source    string
	Symbol    string
	Quote     string
	Invert    bool `json:",omitempty"` // beancount's ^: the source prices the quote in it
}

// PriceFetchConfig is what FetchPrices takes besides the journal.
type PriceFetchConfig struct {
	// The configured sources by name. Only these are asked: none, nothing
	// is fetched.
	Sources map[string]PriceSource
	// Commodity → spec: "yahoo:VTI", "USD:yahoo/VTI", "ecb:EUR",
	// "coingecko:bitcoin", "alphavantage:EUR/USD". Over a commodity
	// directive's price metadata.
	Symbols map[string]string
	// The currency when a spec names none ("" = the journal's main one).
	Quote string
	// Fetch these as well, held or not.
	Commodities []string
}

// PriceFetchResult is what a fetch found.
type PriceFetchResult struct {
	Prices   []Price     // new: days the journal had no price for
	Needs    []PriceNeed // what was asked for
	Unmapped []string    // held, but nothing says where to fetch it
	Skipped  int         // prices fetched for days already priced
	Errors   []string    // one per failed request, keys taken out
}

// PriceSpecs reads a price spec: ledger's source:SYMBOL, beancount's
// QUOTE:source/SYMBOL (^SYMBOL inverted), source/SYMBOL; several
// separated by commas or spaces.
func PriceSpecs(commodity, spec, defQuote string) []PriceNeed {
	out := []PriceNeed{}
	for _, part := range strings.FieldsFunc(spec, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
		part = strings.Trim(part, `"`)
		n := PriceNeed{Commodity: commodity, Quote: defQuote}
		left, right, colon := strings.Cut(part, ":")
		beancount := false
		if colon {
			if src, sym, slash := strings.Cut(right, "/"); slash && pfKnownSource(src) {
				n.Quote, n.Source, n.Symbol = strings.ToUpper(left), pfSourceName(src), sym
				beancount = true
			} else {
				n.Source, n.Symbol = pfSourceName(left), right
			}
		} else if src, sym, slash := strings.Cut(part, "/"); slash {
			n.Source, n.Symbol = pfSourceName(src), sym
			beancount = true
		} else {
			n.Source, n.Symbol = pfSourceName(part), commodity
		}
		// Beancount's ^ inverts; in source:SYMBOL it is the symbol's own
		// (Yahoo's ^GSPC).
		if beancount && strings.HasPrefix(n.Symbol, "^") {
			n.Invert, n.Symbol = true, n.Symbol[1:]
		}
		if n.Symbol == "" {
			n.Symbol = commodity
		}
		if n.Source != "" {
			out = append(out, n)
		}
	}
	return out
}

func pfKnownSource(s string) bool {
	switch pfSourceName(s) {
	case "ecb", "yahoo", "alphavantage", "coingecko", "google", "iex", "coinbase", "quandl", "oanda", "tsp":
		return true
	}
	return false
}

// pfSpecFor is where a commodity's prices come from: the config's map, else
// a commodity directive's price metadata (beancount's `price:`).
func (j *Journal) pfSpecFor(cfg PriceFetchConfig, com string) string {
	if s := cfg.Symbols[com]; s != "" {
		return s
	}
	for _, d := range j.Directives {
		if d.Kind == "commodity" && len(d.Args) > 0 && d.Args[0] == com {
			if s := d.Meta["price"]; s != "" {
				return s
			}
		}
	}
	if s := j.CommodityMeta[com]["price"]; s != "" {
		return s
	}
	return ""
}

// PriceNeeds is what a fetch over from..to would ask for: every commodity
// held at some point in those days (in an asset or liability account),
// and cfg.Commodities, each with the first spec whose source is
// configured; and the held ones nothing says where to fetch.
func (j *Journal) PriceNeeds(cfg PriceFetchConfig, from, to time.Time) ([]PriceNeed, []string) {
	quote := cfg.Quote
	if quote == "" {
		quote = MainCommodity(j)
	}
	from, to = pfDay(from), pfDay(to)
	bal := Mixed{}
	touched := map[string]bool{}
	for _, t := range j.Transactions {
		for _, p := range t.Postings {
			typ := j.TypeOf(p.Account)
			if typ != TypeAssets && typ != TypeLiabilities || p.Amount.Q == nil || p.Amount.Commodity == "" {
				continue
			}
			switch {
			case t.Date.Before(from):
				bal.AddAmount(p.Amount)
			case !t.Date.After(to):
				touched[p.Amount.Commodity] = true
			}
		}
	}
	held := map[string]bool{}
	for _, c := range bal.Commodities() {
		held[c] = true
	}
	for c := range touched {
		held[c] = true
	}
	for _, c := range cfg.Commodities {
		held[c] = true
	}
	coms := []string{}
	for c := range held {
		coms = append(coms, c)
	}
	sort.Strings(coms)
	needs, unmapped := []PriceNeed{}, []string{}
	for _, c := range coms {
		spec := j.pfSpecFor(cfg, c)
		if spec == "" {
			if c != quote {
				unmapped = append(unmapped, c)
			}
			continue
		}
		var pick *PriceNeed
		specs := PriceSpecs(c, spec, quote)
		for i := range specs {
			if cfg.Sources[specs[i].Source] != nil {
				pick = &specs[i]
				break
			}
		}
		if pick == nil && len(specs) > 0 {
			pick = &specs[0] // reported as not configured
		}
		if pick == nil {
			unmapped = append(unmapped, c)
			continue
		}
		if pick.Quote == c && !pick.Invert {
			continue
		}
		needs = append(needs, *pick)
	}
	return needs, unmapped
}

// FetchPrices asks each need's source for its prices over from..to and
// keeps the days have says are not priced yet (have nil: all). A source not
// in sources is not asked: that need's error says so. A need whose every
// day is priced already (weekdays; every day for coins) is not asked
// either. Errors have no keys in them.
func FetchPrices(ctx context.Context, sources map[string]PriceSource, needs []PriceNeed, have func(commodity string, d time.Time) bool,
	from, to time.Time) ([]Price, int, []string) {
	from, to = pfDay(from), pfDay(to)
	out, errs := []Price{}, []string{}
	skipped := 0
	seen := map[string]bool{}
	for _, n := range needs {
		src := sources[n.Source]
		if src == nil {
			errs = append(errs, fmt.Sprintf("%s: the source %q is not configured", n.Commodity, n.Source))
			continue
		}
		if have != nil && pfAllPriced(have, n, from, to) {
			continue
		}
		ps, err := src.Fetch(ctx, PriceRequest{Symbol: n.Symbol, Quote: n.Quote, From: from, To: to})
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", n.Commodity, err))
			continue
		}
		for _, p := range ps {
			d := pfDay(p.Date)
			if d.Before(from) || d.After(to) || p.Price.Q == nil || p.Price.Q.Sign() <= 0 {
				continue
			}
			if have != nil && have(n.Commodity, d) {
				skipped++
				continue
			}
			key := n.Commodity + "\x00" + d.Format("2006-01-02")
			if seen[key] {
				continue
			}
			seen[key] = true
			q := new(big.Rat).Set(p.Price.Q)
			if n.Invert {
				q.Inv(q)
			}
			out = append(out, Price{Date: d, Commodity: n.Commodity, Price: Amount{p.Price.Commodity, q}})
		}
	}
	pfSortPrices(out)
	return out, skipped, errs
}

func pfAllPriced(have func(string, time.Time) bool, n PriceNeed, from, to time.Time) bool {
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		if n.Source != "coingecko" && (d.Weekday() == time.Saturday || d.Weekday() == time.Sunday) {
			continue
		}
		if !have(n.Commodity, d) {
			return false
		}
	}
	return true
}

// pfHave is whether the journal has any price for a commodity on a day.
func (j *Journal) pfHave() func(string, time.Time) bool {
	set := map[string]bool{}
	for _, p := range j.Prices {
		set[p.Commodity+"\x00"+pfDay(p.Date).Format("2006-01-02")] = true
	}
	return func(c string, d time.Time) bool { return set[c+"\x00"+d.Format("2006-01-02")] }
}

// FetchPrices fetches what the journal holds over from..to from the
// configured sources: the days it has no price for yet. The journal is not
// changed; write the result with PriceLines.
func (j *Journal) FetchPrices(ctx context.Context, cfg PriceFetchConfig, from, to time.Time) *PriceFetchResult {
	needs, unmapped := j.PriceNeeds(cfg, from, to)
	res := &PriceFetchResult{Needs: needs, Unmapped: unmapped}
	res.Prices, res.Skipped, res.Errors = FetchPrices(ctx, cfg.Sources, needs, j.pfHave(), from, to)
	// A price in USD for books that write $ is written in $.
	for i := range res.Prices {
		if c := res.Prices[i].Price.Commodity; c != "" {
			res.Prices[i].Price.Commodity = CommodityFor(j, c)
		}
	}
	return res
}

// ---------------------------------------------------------------------------
// Writing them
// ---------------------------------------------------------------------------

// pfPlaces is how many decimals a price needs (at least the commodity's,
// at most 8).
func pfPlaces(q *big.Rat, least int) int {
	for n := least; n < 8; n++ {
		if r, ok := new(big.Rat).SetString(q.FloatString(n)); ok && r.Cmp(q) == 0 {
			return n
		}
	}
	return 8
}

// PriceLines writes prices as the journal writes them: `P 2026-12-22 VTI
// $290.15` for ledger and hledger, `2026-12-22 price VTI 290.15 USD` for
// beancount ("" = the journal's own dialect). An amount takes the
// commodity's style, with as many decimals as the price needs (an
// exchange rate keeps its four).
func (j *Journal) PriceLines(ps []Price, dialect string) []string {
	if dialect == "" {
		dialect = j.Dialect
	}
	out := []string{}
	for _, p := range ps {
		c := p.Price.Commodity
		st := j.Styles.style(c)
		st.Precision = pfPlaces(p.Price.Q, st.Precision)
		date := p.Date.Format("2006-01-02")
		if dialect == "beancount" {
			out = append(out, fmt.Sprintf("%s price %s %s %s", date, p.Commodity, numberText(p.Price.Q, st.Precision, Style{}), c))
			continue
		}
		amt := Styles{c: &st}.Format(c, p.Price.Q)
		out = append(out, fmt.Sprintf("P %s %s %s", date, quoteCommodity(p.Commodity), amt))
	}
	return out
}
