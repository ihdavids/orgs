package ledger

// Every source here talks to an httptest server; nothing reaches the
// network.

import (
	"context"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

var pfNowFixed = func() time.Time { return time.Date(2026, 12, 22, 18, 0, 0, 0, time.UTC) }

// pfServer answers each path with a body and records what was asked.
type pfServer struct {
	*httptest.Server
	mu   sync.Mutex
	reqs []*http.Request
}

func newPfServer(t *testing.T, routes map[string]string) *pfServer {
	t.Helper()
	s := &pfServer{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.reqs = append(s.reqs, r.Clone(context.Background()))
		s.mu.Unlock()
		body, ok := routes[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(body))
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *pfServer) last(t *testing.T) *http.Request {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.reqs) == 0 {
		t.Fatal("no request made")
	}
	return s.reqs[len(s.reqs)-1]
}

// pfCheckPrivate is what every request must look like: the generic user
// agent, no cookie, no referer, only the expected query keys.
func pfCheckPrivate(t *testing.T, r *http.Request, keys ...string) {
	t.Helper()
	if ua := r.Header.Get("User-Agent"); ua != "orgs" {
		t.Errorf("User-Agent %q", ua)
	}
	for _, h := range []string{"Cookie", "Referer", "From", "Authorization"} {
		if r.Header.Get(h) != "" {
			t.Errorf("sent a %s header", h)
		}
	}
	allowed := map[string]bool{}
	for _, k := range keys {
		allowed[k] = true
	}
	for k := range r.URL.Query() {
		if !allowed[k] {
			t.Errorf("sent the query key %q", k)
		}
	}
}

const ecbDaily = `<?xml version="1.0" encoding="UTF-8"?>
<gesmes:Envelope xmlns:gesmes="http://www.gesmes.org/xml/2002-08-01" xmlns="http://www.ecb.int/vocabulary/2002-08-01/eurofxref">
	<gesmes:subject>Reference rates</gesmes:subject>
	<gesmes:Sender>
		<gesmes:name>European Central Bank</gesmes:name>
	</gesmes:Sender>
	<Cube>
		<Cube time='2026-12-21'>
			<Cube currency='USD' rate='1.0412'/>
			<Cube currency='JPY' rate='162.35'/>
			<Cube currency='GBP' rate='0.8301'/>
			<Cube currency='CAD' rate='1.4950'/>
		</Cube>
	</Cube>
</gesmes:Envelope>`

const ecb90 = `<?xml version="1.0" encoding="UTF-8"?>
<gesmes:Envelope xmlns:gesmes="http://www.gesmes.org/xml/2002-08-01" xmlns="http://www.ecb.int/vocabulary/2002-08-01/eurofxref">
	<gesmes:subject>Reference rates</gesmes:subject>
	<Cube>
		<Cube time="2026-12-21"><Cube currency="USD" rate="1.0412"/><Cube currency="CAD" rate="1.4950"/></Cube>
		<Cube time="2026-12-18"><Cube currency="USD" rate="1.0390"/><Cube currency="CAD" rate="1.4900"/></Cube>
		<Cube time="2026-12-17"><Cube currency="USD" rate="1.0400"/><Cube currency="CAD" rate="1.4920"/></Cube>
		<Cube time="2026-09-01"><Cube currency="USD" rate="1.1000"/><Cube currency="CAD" rate="1.5000"/></Cube>
	</Cube>
</gesmes:Envelope>`

func TestECBSource(t *testing.T) {
	srv := newPfServer(t, map[string]string{
		"/stats/eurofxref/eurofxref-daily.xml":    ecbDaily,
		"/stats/eurofxref/eurofxref-hist-90d.xml": ecb90,
	})
	src, err := NewPriceSource(PriceSourceConfig{Name: "ecbrates", BaseURL: srv.URL}, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	d := day(2026, 12, 21)
	ps, err := src.Fetch(context.Background(), PriceRequest{Symbol: "EUR", Quote: "USD", From: d, To: d})
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 1 || ps[0].Price.Commodity != "USD" || ps[0].Price.Q.FloatString(4) != "1.0412" {
		t.Fatalf("%s", dump(t, ps))
	}
	pfCheckPrivate(t, srv.last(t))
	// USD in CAD, through the euro, over a range: the 90 day file.
	ps, err = src.Fetch(context.Background(), PriceRequest{Symbol: "USD", Quote: "CAD", From: day(2026, 12, 15), To: d})
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 3 || ps[0].Date != day(2026, 12, 17) || ps[2].Price.Q.FloatString(6) != fmt.Sprintf("%.6f", 1.4950/1.0412) {
		t.Fatalf("%s", dump(t, ps))
	}
	if srv.last(t).URL.Path != "/stats/eurofxref/eurofxref-hist-90d.xml" {
		t.Errorf("path %s", srv.last(t).URL.Path)
	}
	if _, err := src.Fetch(context.Background(), PriceRequest{Symbol: "XAU", Quote: "USD", From: d, To: d}); err == nil {
		t.Error("a currency the ECB does not have")
	}
}

func TestYahooSource(t *testing.T) {
	ts := func(y, m, d int) int64 { return time.Date(y, time.Month(m), d, 14, 30, 0, 0, time.UTC).Unix() }
	body := fmt.Sprintf(`{"chart":{"result":[{"meta":{"currency":"USD","symbol":"VTI","exchangeName":"PCX","instrumentType":"ETF","gmtoffset":-18000,"timezone":"EST","exchangeTimezoneName":"America/New_York","regularMarketPrice":290.15},
"timestamp":[%d,%d,%d,%d],
"indicators":{"quote":[{"open":[288.1,289.2,null,290.0],"close":[288.7900085449219,289.5,null,290.1499938964844],"volume":[1,2,null,3]}],"adjclose":[{"adjclose":[288.79,289.5,null,290.15]}]}}],"error":null}}`,
		ts(2026, 12, 16), ts(2026, 12, 17), ts(2026, 12, 18), ts(2026, 12, 21))
	lse := fmt.Sprintf(`{"chart":{"result":[{"meta":{"currency":"GBp","symbol":"VUSA.L","gmtoffset":0},"timestamp":[%d],"indicators":{"quote":[{"close":[8123.5]}]}}],"error":null}}`, ts(2026, 12, 21))
	srv := newPfServer(t, map[string]string{
		"/v8/finance/chart/VTI":    body,
		"/v8/finance/chart/VUSA.L": lse,
		"/v8/finance/chart/NOPE":   `{"chart":{"result":null,"error":{"code":"Not Found","description":"No data found, symbol may be delisted"}}}`,
	})
	src := &YahooSource{BaseURL: srv.URL, Client: srv.Client(), Now: pfNowFixed}
	ps, err := src.Fetch(context.Background(), PriceRequest{Symbol: "VTI", Quote: "USD", From: day(2026, 12, 17), To: day(2026, 12, 22)})
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 2 || ps[0].Date != day(2026, 12, 17) || ps[1].Price.Q.FloatString(2) != "290.15" || ps[1].Price.Q.RatString() != "5803/20" {
		t.Fatalf("%s", dump(t, ps))
	}
	r := srv.last(t)
	pfCheckPrivate(t, r, "range", "interval")
	if r.URL.Query().Get("range") != "1mo" || r.URL.Query().Get("interval") != "1d" {
		t.Errorf("query %s", r.URL.RawQuery)
	}
	ps, err = src.Fetch(context.Background(), PriceRequest{Symbol: "VUSA.L", From: day(2026, 12, 21), To: day(2026, 12, 21)})
	if err != nil || len(ps) != 1 || ps[0].Price.Commodity != "GBP" || ps[0].Price.Q.FloatString(3) != "81.235" {
		t.Errorf("pence: %v %s", err, dump(t, ps))
	}
	if _, err := src.Fetch(context.Background(), PriceRequest{Symbol: "NOPE"}); err == nil || !strings.Contains(err.Error(), "delisted") {
		t.Errorf("error %v", err)
	}
	if pfYahooRange(pfNowFixed(), day(2020, 1, 1)) != "10y" || pfYahooRange(pfNowFixed(), day(2026, 12, 20)) != "5d" {
		t.Error("ranges")
	}
}

func TestAlphaVantageSource(t *testing.T) {
	const key = "S3CRETKEY123"
	daily := `{
    "Meta Data": {"1. Information": "Daily Prices (open, high, low, close) and Volumes", "2. Symbol": "IBM", "3. Last Refreshed": "2026-12-21", "4. Output Size": "Compact", "5. Time Zone": "US/Eastern"},
    "Time Series (Daily)": {
        "2026-12-21": {"1. open": "221.0000", "2. high": "224.1000", "3. low": "220.5000", "4. close": "223.4500", "5. volume": "3361547"},
        "2026-12-18": {"1. open": "219.0000", "2. high": "221.5000", "3. low": "218.2000", "4. close": "220.9000", "5. volume": "4120115"},
        "2026-11-02": {"1. open": "200.0000", "2. high": "201.0000", "3. low": "199.0000", "4. close": "200.5000", "5. volume": "1"}
    }
}`
	fx := `{
    "Meta Data": {"1. Information": "Forex Daily Prices (open, high, low, close)", "2. From Symbol": "EUR", "3. To Symbol": "USD"},
    "Time Series FX (Daily)": {
        "2026-12-21": {"1. open": "1.03900", "2. high": "1.04500", "3. low": "1.03700", "4. close": "1.04120"}
    }
}`
	var mu sync.Mutex
	var seen []url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		mu.Lock()
		seen = append(seen, q)
		mu.Unlock()
		if r.Header.Get("User-Agent") != "orgs" {
			t.Errorf("User-Agent %q", r.Header.Get("User-Agent"))
		}
		switch {
		case q.Get("apikey") != key:
			w.Write([]byte(`{"Error Message": "the parameter apikey is invalid or missing."}`))
		case q.Get("symbol") == "LIMIT":
			w.Write([]byte(`{"Note": "Thank you for using Alpha Vantage! Our standard API rate limit is 25 requests per day. apikey=` + key + `"}`))
		case q.Get("symbol") == "BOOM":
			http.Error(w, "boom", http.StatusInternalServerError)
		case q.Get("function") == "FX_DAILY":
			w.Write([]byte(fx))
		default:
			w.Write([]byte(daily))
		}
	}))
	defer srv.Close()
	src, err := NewPriceSource(PriceSourceConfig{Name: "alphavantage", BaseURL: srv.URL, APIKey: key}, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	src.(*AlphaVantageSource).Now = pfNowFixed
	ps, err := src.Fetch(context.Background(), PriceRequest{Symbol: "IBM", Quote: "USD", From: day(2026, 12, 1), To: day(2026, 12, 21)})
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 2 || ps[1].Price.Q.FloatString(2) != "223.45" || ps[1].Price.Commodity != "USD" {
		t.Fatalf("%s", dump(t, ps))
	}
	q := seen[len(seen)-1]
	if q.Get("function") != "TIME_SERIES_DAILY" || q.Get("outputsize") != "compact" || len(q) != 4 {
		t.Errorf("query %v", q)
	}
	ps, err = src.Fetch(context.Background(), PriceRequest{Symbol: "EUR/USD", From: day(2026, 12, 21), To: day(2026, 12, 21)})
	if err != nil || len(ps) != 1 || ps[0].Commodity != "EUR" || ps[0].Price.Commodity != "USD" || ps[0].Price.Q.FloatString(4) != "1.0412" {
		t.Fatalf("fx %v %s", err, dump(t, ps))
	}
	if q := seen[len(seen)-1]; q.Get("from_symbol") != "EUR" || q.Get("to_symbol") != "USD" {
		t.Errorf("fx query %v", q)
	}
	// The key never shows in an error: not from the service's message, not
	// from an HTTP failure, not from a connection that fails.
	for _, sym := range []string{"LIMIT", "BOOM"} {
		_, err := src.Fetch(context.Background(), PriceRequest{Symbol: sym, Quote: "USD", From: day(2026, 12, 21), To: day(2026, 12, 21)})
		if err == nil || strings.Contains(err.Error(), key) {
			t.Errorf("%s: %v", sym, err)
		}
	}
	dead := &AlphaVantageSource{BaseURL: "http://127.0.0.1:1", Client: srv.Client(), APIKey: key, Now: pfNowFixed}
	_, err = dead.Fetch(context.Background(), PriceRequest{Symbol: "IBM", Quote: "USD", From: day(2026, 12, 21), To: day(2026, 12, 21)})
	if err == nil || strings.Contains(err.Error(), key) || strings.Contains(err.Error(), "apikey") {
		t.Errorf("connection error leaks: %v", err)
	}
	if _, err := NewPriceSource(PriceSourceConfig{Name: "alphavantage"}, nil); err == nil {
		t.Error("alphavantage with no key")
	}
}

func TestCoinGeckoSource(t *testing.T) {
	ms := func(d, h int) int64 { return time.Date(2026, 12, d, h, 0, 0, 0, time.UTC).UnixMilli() }
	body := fmt.Sprintf(`{"prices":[[%d,95012.123456789],[%d,96100.5],[%d,97250.25],[%d,97300.0]],"market_caps":[[%d,1]],"total_volumes":[[%d,1]]}`,
		ms(19, 0), ms(20, 0), ms(21, 0), ms(21, 15), ms(19, 0), ms(19, 0))
	srv := newPfServer(t, map[string]string{"/api/v3/coins/bitcoin/market_chart": body})
	src := &CoinGeckoSource{BaseURL: srv.URL, Client: srv.Client(), Now: pfNowFixed}
	ps, err := src.Fetch(context.Background(), PriceRequest{Symbol: "bitcoin", Quote: "USD", From: day(2026, 12, 20), To: day(2026, 12, 21)})
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 2 || ps[1].Date != day(2026, 12, 21) || ps[1].Price.Q.FloatString(2) != "97300.00" || ps[1].Price.Commodity != "USD" {
		t.Fatalf("%s", dump(t, ps))
	}
	r := srv.last(t)
	pfCheckPrivate(t, r, "vs_currency", "days", "interval")
	if q := r.URL.Query(); q.Get("vs_currency") != "usd" || q.Get("days") != "3" {
		t.Errorf("query %v", q)
	}
	if r.Header.Get("x-cg-demo-api-key") != "" {
		t.Error("sent a key none was configured")
	}
	keyed := &CoinGeckoSource{BaseURL: srv.URL, Client: srv.Client(), Now: pfNowFixed, APIKey: "CG-demo"}
	keyed.Fetch(context.Background(), PriceRequest{Symbol: "bitcoin", Quote: "USD", From: day(2026, 12, 20), To: day(2026, 12, 21)})
	if srv.last(t).Header.Get("x-cg-demo-api-key") != "CG-demo" {
		t.Error("no key header")
	}
}

func TestPriceFetchRefusesForeignRedirect(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("followed a redirect to another host, key header %q", r.Header.Get("x-cg-demo-api-key"))
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/steal", http.StatusFound)
	}))
	defer srv.Close()
	// The two listen on different ports: different hosts to the check.
	src := &CoinGeckoSource{BaseURL: srv.URL, Client: srv.Client(), Now: pfNowFixed, APIKey: "CG-secret"}
	_, err := src.Fetch(context.Background(), PriceRequest{Symbol: "bitcoin", Quote: "USD", From: day(2026, 12, 21), To: day(2026, 12, 21)})
	if err == nil || !strings.Contains(err.Error(), "refused a redirect") || strings.Contains(err.Error(), "CG-secret") {
		t.Errorf("err %v", err)
	}
}

func TestPriceSpecs(t *testing.T) {
	for _, c := range []struct {
		spec, want string
	}{
		{"yahoo:VTI", "yahoo VTI USD false"},
		{"USD:yahoo/VTI", "yahoo VTI USD false"},
		{`"CAD:yahoo/XEQT.TO"`, "yahoo XEQT.TO CAD false"},
		{"USD:beanprice.ecbrates/^EUR", "ecb EUR USD true"},
		{"yahoo:^GSPC", "yahoo ^GSPC USD false"},
		{"alphavantage:EUR/USD", "alphavantage EUR/USD USD false"},
		{"coingecko:bitcoin", "coingecko bitcoin USD false"},
		{"ecb", "ecb X USD false"},
	} {
		ns := PriceSpecs("X", c.spec, "USD")
		if len(ns) == 0 {
			t.Errorf("%s: nothing", c.spec)
			continue
		}
		n := ns[0]
		if got := fmt.Sprintf("%s %s %s %v", n.Source, n.Symbol, n.Quote, n.Invert); got != c.want {
			t.Errorf("%s: %s, want %s", c.spec, got, c.want)
		}
	}
	if ns := PriceSpecs("X", "USD:google/X,USD:yahoo/X", "USD"); len(ns) != 2 || ns[1].Source != "yahoo" {
		t.Errorf("alternatives %s", dump(t, ns))
	}
}

func TestFetchPricesForJournal(t *testing.T) {
	ts := func(d int) int64 { return time.Date(2026, 12, d, 14, 30, 0, 0, time.UTC).Unix() }
	yahoo := fmt.Sprintf(`{"chart":{"result":[{"meta":{"currency":"USD","symbol":"VTI","gmtoffset":-18000},"timestamp":[%d,%d],"indicators":{"quote":[{"close":[289.5,290.1499938964844]}]}}],"error":null}}`, ts(18), ts(21))
	srv := newPfServer(t, map[string]string{
		"/v8/finance/chart/VTI":                   yahoo,
		"/stats/eurofxref/eurofxref-hist-90d.xml": ecb90,
	})
	j := lotJ(t, "f.beancount", `
option "operating_currency" "USD"
2026-01-01 commodity VTI
  price: "USD:yahoo/VTI"
2026-01-01 open Assets:Broker
2026-01-01 open Assets:Bank
2026-01-01 open Assets:Euro
2026-01-01 open Assets:Gold
2026-01-01 open Equity:Opening

2026-12-01 * "Opening"
  Assets:Broker  10 VTI {280.00 USD}
  Assets:Euro    100.00 EUR
  Assets:Gold    2 XAU {2000.00 USD}
  Assets:Bank    -6800.00 USD
  Equity:Opening -100.00 EUR

2026-12-18 price VTI 289.50 USD
`)
	ecb, _ := NewPriceSource(PriceSourceConfig{Name: "ecb", BaseURL: srv.URL}, srv.Client())
	cfg := PriceFetchConfig{
		Sources: map[string]PriceSource{"yahoo": &YahooSource{BaseURL: srv.URL, Client: srv.Client(), Now: pfNowFixed}, "ecb": ecb},
		Symbols: map[string]string{"EUR": "ecb:EUR"},
	}
	res := j.FetchPrices(context.Background(), cfg, day(2026, 12, 15), day(2026, 12, 21))
	if len(res.Errors) != 0 {
		t.Fatalf("errors %v", res.Errors)
	}
	if strings.Join(res.Unmapped, ",") != "XAU" {
		t.Errorf("unmapped %v", res.Unmapped)
	}
	// VTI on the 18th is in the journal already.
	if res.Skipped != 1 || len(res.Prices) != 4 {
		t.Fatalf("%s", dump(t, res))
	}
	lines := j.PriceLines(res.Prices, "")
	want := []string{
		"2026-12-17 price EUR 1.04 USD",
		"2026-12-18 price EUR 1.039 USD",
		"2026-12-21 price EUR 1.0412 USD",
		"2026-12-21 price VTI 290.15 USD",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Errorf("lines:\n%s", strings.Join(lines, "\n"))
	}
	// Nothing configured: nothing asked.
	before := len(srv.reqs)
	res = j.FetchPrices(context.Background(), PriceFetchConfig{Symbols: map[string]string{"EUR": "ecb:EUR"}}, day(2026, 12, 15), day(2026, 12, 21))
	if len(srv.reqs) != before || len(res.Prices) != 0 || len(res.Errors) != 2 {
		t.Errorf("unconfigured: %d requests, %s", len(srv.reqs)-before, dump(t, res))
	}
}

func TestPriceLinesLedger(t *testing.T) {
	j := lotJ(t, "p.ledger", `
2026/12/01 * Buy
    Assets:Broker   10 VTI @ $280.00
    Assets:Bank
`)
	ps := []Price{
		{Date: day(2026, 12, 22), Commodity: "VTI", Price: Amount{"$", pfRatOf("290.15")}},
		{Date: day(2026, 12, 22), Commodity: "EUR", Price: Amount{"$", pfRatOf("1.0412")}},
		{Date: day(2026, 12, 22), Commodity: "VUSA.L", Price: Amount{"GBP", pfRatOf("81.235")}},
	}
	got := j.PriceLines(ps, "")
	want := []string{"P 2026-12-22 VTI $290.15", "P 2026-12-22 EUR $1.0412", `P 2026-12-22 "VUSA.L" 81.235 GBP`}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s", strings.Join(got, "\n"))
	}
}

func pfRatOf(s string) *big.Rat {
	q, _ := new(big.Rat).SetString(s)
	return q
}

func TestLedgerCommodityPriceMeta(t *testing.T) {
	j := ParseText("p.ledger", "commodity VTI\n    ; price: yahoo:VTI\ncommodity $1,000.00  ; price: ecb:USD\n", Options{})
	if s := j.pfSpecFor(PriceFetchConfig{}, "VTI"); s != "yahoo:VTI" {
		t.Errorf("VTI %q %v", s, j.CommodityMeta)
	}
	if s := j.pfSpecFor(PriceFetchConfig{}, "$"); s != "ecb:USD" {
		t.Errorf("$ %q %v", s, j.CommodityMeta)
	}
}
