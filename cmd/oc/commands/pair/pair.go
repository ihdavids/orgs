package pair

// Pairs a phone with the server: asks for a one-use code (POST /mobile/pair,
// internal/app/orgs/mobilepair.go) and shows it as a QR code holding the
// phone app's address. The phone's camera opens it, the app trades the code
// for a login, and nobody types a password on a phone keyboard.
//
//	orgs pair                         a QR code for the address this client uses
//	orgs pair -url https://box.tail1234.ts.net    the address the phone will use
//	orgs pair -svg pair.svg           the QR code as a picture as well
//	orgs pair -list                   the paired phones
//	orgs pair -forget ID              stop notifying a phone

import (
	"flag"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/ihdavids/orgs/cmd/oc/commands"
	"github.com/ihdavids/orgs/internal/common"
	"github.com/ihdavids/orgs/internal/common/qr"
)

type Pair struct {
	Url    string
	Svg    string
	List   bool
	Forget string
	fset   *flag.FlagSet
}

func (self *Pair) Unmarshal(unmarshal func(interface{}) error) error { return unmarshal(self) }
func (self *Pair) StartPlugin(manager *common.PluginManager)          {}
func (self *Pair) HelpGroup() string                                  { return "The server" }

func (self *Pair) SetupParameters(fset *flag.FlagSet) {
	self.fset = fset
	fset.StringVar(&self.Url, "url", "", "the address the phone reaches the server at (default: mobile.url in the yaml, else this client's -url)")
	fset.StringVar(&self.Svg, "svg", "", "also write the QR code to this svg file")
	fset.BoolVar(&self.List, "list", false, "list the paired phones")
	fset.StringVar(&self.Forget, "forget", "", "forget a paired phone by its id: its notifications stop")
}

// A code read off the screen in threes is easier to type.
func spaced(code string) string {
	if len(code) != 10 {
		return code
	}
	return code[:4] + "-" + code[4:8] + "-" + code[8:]
}

// secureEnough says whether a phone browser will treat the address as a
// secure context: https, or the phone's own localhost (adb reverse).
func secureEnough(link string) bool {
	u, err := url.Parse(link)
	if err != nil {
		return false
	}
	h := u.Hostname()
	return u.Scheme == "https" || h == "localhost" || h == "127.0.0.1"
}

func (self *Pair) Exec(core *commands.Core) {
	switch {
	case self.List:
		devs, err := commands.SendReceiveGetErr[[]common.MobileDevice](core, "mobile/devices", nil)
		if err != nil {
			commands.Fail("pair: %v", err)
			os.Exit(1)
		}
		commands.Render(devs, func() {
			if len(devs) == 0 {
				fmt.Println("No phones paired. Run orgs pair.")
			}
			for _, d := range devs {
				push := "no notifications"
				if d.Push {
					push = "notifications on"
				}
				seen := d.LastSeen
				if seen == "" {
					seen = "never"
				}
				fmt.Printf("%s  %-20s paired %s  last seen %s  %s\n", d.Id, d.Name, d.Paired[:10], seen, push)
			}
		})
		return
	case self.Forget != "":
		res, err := commands.SendReceiveDelete[common.ResultMsg](core, "mobile/devices", map[string]string{"id": self.Forget})
		if err == commands.ErrDryRun {
			return
		}
		if err != nil || !res.Ok {
			commands.Fail("pair: %v %s", err, res.Msg)
			os.Exit(1)
		}
		fmt.Fprintln(os.Stderr, "Forgotten: its notifications stop. Its login still renews until server.refreshExpiry runs out; change orgJWS and orgJWE to end every login now.")
		return
	}

	base := self.Url
	if base == "" {
		base = core.Rest.Url
	}
	res, err := commands.SendReceivePostErr[struct{ Base string }, common.MobilePair](core, "mobile/pair", &struct{ Base string }{base})
	if err == commands.ErrDryRun {
		return
	}
	if err != nil || !res.Ok || res.Code == "" {
		commands.Fail("pair: the server gave no pairing code (%v %s) - is it older than this command, or are you not logged in?", err, res.Msg)
		os.Exit(1)
	}
	if commands.RenderOne(res, nil) {
		return
	}
	code, err := qr.Encode(res.Url)
	if err != nil {
		commands.Fail("pair: %v", err)
		os.Exit(1)
	}
	if self.Svg != "" {
		if err := os.WriteFile(self.Svg, []byte(code.SVG(8, 4)), 0644); err != nil {
			commands.Fail("pair: %v", err)
			os.Exit(1)
		}
		commands.Wrote("svg", self.Svg)
	}
	fmt.Print(code.Terminal(commands.Colour(), 2))
	until := res.Expires
	if t, err := time.Parse(time.RFC3339, res.Expires); err == nil {
		until = t.Format("15:04")
	}
	fmt.Printf("\nScan with the phone's camera, or open %s\n", res.Url)
	fmt.Printf("and type the code %s. It works once, until %s.\n", spaced(res.Code), until)
	if !secureEnough(res.Url) {
		fmt.Fprintf(os.Stderr, "\nNote: %s is not https. The app opens, but Chrome will not install it,\n"+
			"keep it offline or send notifications without https. Over your own VPN, orgs cert -ca -host <address>\n"+
			"and allowHttps: true give the server one (tailscale serve does it in one command instead).\n"+
			"\"Getting it on your phone\" in orgs help pair has the steps; then orgs pair -url https://...\n",
			strings.TrimSuffix(res.Url[:strings.Index(res.Url, "/m/")], "/"))
	}
}

func init() {
	commands.AddCmd("pair", "pair a phone with the phone app: orgs pair [-url https://...]", func() commands.Cmd {
		return &Pair{}
	})
}
