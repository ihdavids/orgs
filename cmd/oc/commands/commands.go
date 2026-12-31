package commands

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/gorilla/rpc/json"
	"github.com/ihdavids/orgs/internal/common"
)

// DashWords is implemented by a command that takes words beginning with a dash
// as *words*: `orgs tag -someday` means take the tag off.
//
// Go's flag package reads `-someday` as an undefined flag and, with a flag set
// made with ExitOnError, kills the process before the command ever runs. The
// alternatives are all worse than they look: `!someday` is history expansion in
// bash, `~someday` is tilde expansion, and making the caller write `-rm someday`
// for the other half of a pair whose first half is `+work` is asking them to
// remember which side of the pair they are on.
//
// So main.go takes those words off the line before the parse and hands them
// here. It only takes a word that is **not a flag this command defines**, which
// is what keeps `-json` a flag and `-someday` a word with no list to maintain.
type DashWords interface {
	TakeDashWords(words []string)
}

// Grouped lets a command say which heading it belongs under in `orgs help`.
//
// The groups are otherwise a table in the help command, which is right for the
// commands that are compiled in and wrong for the ones that are not: every
// filter in the yaml is registered as a command of its own, so the table can
// never name them and they all landed under "Other" - forty lines of a listing
// whose heading said nothing about what they were.
type Grouped interface {
	HelpGroup() string
}

// Offline is implemented by a command that does not talk to a server at all.
//
// `orgs completion zsh` prints a shell script; `orgs initconfig` prints a yaml
// file; `orgs help` reads the registry it is already holding. None of them has
// anything to authenticate to, and all of them were being stopped by the token
// check on the way in - which made the completion generator unusable on exactly
// the machines where somebody was setting the tool up for the first time.
type Offline interface {
	NeedsNoServer() bool
}

type Cmd interface {
	StartPlugin(manager *common.PluginManager)
	Unmarshal(unmarshal func(interface{}) error) error
	Exec(core *Core)
	SetupParameters(*flag.FlagSet)
}

type PluginDef struct {
	Name   string
	Plugin Cmd
}

type PluginIdentifier struct {
	Name string `yaml:"name"`
}

func (self *PluginDef) UnmarshalYAML(unmarshal func(interface{}) error) error {
	var id = PluginIdentifier{""}
	res := unmarshal(&id)
	if res != nil {
		return res
	}
	if creator, ok := CmdRegistry[id.Name]; ok {
		self.Plugin = creator.Cmd
		self.Name = id.Name
		return self.Plugin.Unmarshal(unmarshal)
	}
	return fmt.Errorf("Failed to create plugin %s", id.Name)
}

// The poller registry has the definitions of all known pollers
type CmdCreator func() Cmd
type CmdParams func()

/*
// This can be used in a yaml file to handle flag parsing.
type CmdArgs struct {
	Have   bool
	Args   string
	Params CmdParams
}

func (i *CmdArgs) String() string {
	return "arguments for the module"
}

// This is set as part of calling the --module
func (i *CmdArgs) Set(value string) error {
	i.Args = value
	i.Have = true
	if i.Params != nil {
		i.Params()
	}

	//fmt.Printf("SET: %s\n", value)
	return nil
}
*/

type CmdCreatorThunk struct {
	Name string
	Cmd  Cmd
	//Args      *CmdArgs
	Usage string
	Flags *flag.FlagSet
}

var CmdRegistry = map[string]*CmdCreatorThunk{}

// QueryFunctions names the functions a query may call, from the server's own
// function map (set by internal/app/orgs, which this package cannot import).
// nil in a binary without the server.
var QueryFunctions func() []string

func AddCmd(name string, usage string, creator CmdCreator) {
	//fmt.Printf("ADDING PLUGIN: %s\n", name)
	CmdRegistry[name] = &CmdCreatorThunk{Name: name, Cmd: creator() /*Args: new(CmdArgs),*/, Usage: usage}
	//CmdRegistry[name].Args = flag.NewFlagSet(name, flag.ExitOnError )
	//flag.BoolVar(&CmdRegistry[name].Args.Have, name, false, usage)
}

// Renamed holds a command's old names: the word someone used to type, read as
// the command it is now called. Not listed in help or completion.
var Renamed = map[string]string{}

// Rename keeps an old command name working after the command was renamed.
func Rename(old, now string) { Renamed[old] = now }

func Find(name string) *CmdCreatorThunk {
	if v, ok := CmdRegistry[name]; ok {
		return v
	}
	return nil
}

var (
	newline = []byte{'\n'}
	space   = []byte{' '}
)

type StartServerThunk func(sets *common.ServerSettings)

type Core struct {
	Messages       chan string
	Send           chan []byte
	Rest           common.Rest
	EditorTemplate []string
	ConfigFile     string
	StartServer    StartServerThunk
	ServerSettings *common.ServerSettings
	// Renews the session's token, for a command that runs longer than one
	// lasts (`orgs lsp` lives as long as the editor). Set in main.go, where
	// the refresh and the config it writes to live; nil when there is none.
	Refresh func() bool
}

func NewCore(rurl string, sets *common.ServerSettings) *Core {
	core := new(Core)
	core.Rest = common.Rest{Url: rurl, Header: http.Header{}}
	// TODO: Make this configurable
	core.Rest.Insecure()
	core.ServerSettings = sets
	return core
}

const (
	// Time allowed to write a message to the peer.
	writeWait = 10 * time.Second

	// Time allowed to read the next pong message from the peer.
	pongWait = 60 * time.Second

	// Send pings to peer with this period. Must be less than pongWait.
	pingPeriod = (pongWait * 9) / 10

	// Maximum message size allowed from peer.
	maxMessageSize = common.MaxMessageSize
)

func T(format string, args ...interface{}) {
	//return
	if _, file, line, ok := runtime.Caller(1); ok {
		msg := fmt.Sprintf(format, args...)
		log.Printf("%s:%d:%s", file, line, msg)
	} else {
		log.Printf("?:?:"+format, args...)
	}
}

// readPump pumps messages from the websocket connection to the hub.
//
// The application runs readPump in a per-connection goroutine. The application
// ensures that there is at most one reader on a connection by executing all
// reads from this goroutine.
/*
func (self *Core) readPump() {
	defer func() {
		//self.Messages <- c
		//self.ws.Close()
		self.conn.Close()
	}()
	self.conn.SetReadLimit(maxMessageSize)
	self.conn.SetReadDeadline(time.Now().Add(pongWait))
	self.conn.SetPongHandler(func(string) error { self.conn.SetReadDeadline(time.Now().Add(pongWait)); return nil })
	for {
		_, message, err := self.conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				log.Printf("error: %v", err)
			}
			break
		}
		//message = bytes.TrimSpace(bytes.Replace(message, newline, space, -1))
		//c.hub.broadcast <- message
		T("READ: %s", message)
		self.Messages <- (string)(message)
	}
}
*/
func Decode[T any](data string, obj *T) {
	json.DecodeClientResponse(strings.NewReader(data), obj)
}

func ReceiveAndDecode[RESP any](core *Core, obj *RESP) {
	select {
	case res := <-core.Messages:
		T(" GOT MESSAGE (ReceiveAndDecode)")
		json.DecodeClientResponse(strings.NewReader(res), obj)
	case <-time.After(60 * time.Second):
		T("Failed to read after 15 seconds")
		log.Panic("Failed to read after X seconds")
	}
}

func EncodeAndSend[T any](core *Core, name string, args *T) {
	r, err := json.EncodeClientRequest(name, args)
	//log.Println("REQUEST: ", string(r))
	if err != nil {
		log.Println("ERROR: ", err)
	}
	core.SendData(r)
}

func SendReceiveRpc[RPC any, RESP any](core *Core, name string, args *RPC, resp *RESP) {
	T("SEND: %s", name)
	EncodeAndSend(core, name, args)

	T("RCV: %s", name)
	ReceiveAndDecode(core, resp)
}

func SendReceiveGet[RESP any](core *Core, name string, ps map[string]string, resp *RESP) {
	*resp = common.RestGet[RESP](&core.Rest, name, ps)
}

func SendReceivePost[RPC any, RESP any](core *Core, name string, args *RPC, resp *RESP) {
	// Every write a command makes comes through here, which is why -dry-run is
	// answered here rather than in each command: one written tomorrow gets it
	// without asking, and one that forgets to ask cannot write anyway.
	if Wrote("POST /"+name, args) {
		return
	}
	*resp, _ = common.RestPost[RESP](&core.Rest, name, args)
}

// SendReceiveGetOr is a read whose failure is not interesting: it answers with
// the zero value rather than making every caller write the same three lines.
// A listing that comes back empty prints an empty listing, which is the right
// thing to show and the right thing for a program reading json to receive.
func SendReceiveGetOr[RESP any](core *Core, name string, ps map[string]string) RESP {
	resp, err := common.RestGetErr[RESP](&core.Rest, name, ps)
	if err != nil {
		var zero RESP
		return zero
	}
	return resp
}

// SendReceiveGetErr is SendReceiveGet with the error handed back rather than
// printed and swallowed. A command that is about to print a listing does not
// care; anything that has to decide what to do next does.
func SendReceiveGetErr[RESP any](core *Core, name string, ps map[string]string) (RESP, error) {
	return common.RestGetErr[RESP](&core.Rest, name, ps)
}

// SendReceivePostErr is the same for a write, and it too refuses on -dry-run -
// saying so in the error rather than answering with a zero value that reads
// like a failure.
func SendReceivePostErr[RPC any, RESP any](core *Core, name string, args *RPC) (RESP, error) {
	var zero RESP
	if Wrote("POST /"+name, args) {
		return zero, ErrDryRun
	}
	return common.RestPost[RESP](&core.Rest, name, args)
}

// SendReceiveDelete is a removal, and like a POST it refuses on -dry-run: a
// delete is a write, whatever verb carries it.
func SendReceiveDelete[RESP any](core *Core, name string, ps map[string]string) (RESP, error) {
	var zero RESP
	if Wrote("DELETE /"+name, ps) {
		return zero, ErrDryRun
	}
	return common.RestDelete[RESP](&core.Rest, name, ps)
}

// ErrDryRun is what a write answers with when -dry-run stopped it. It is not a
// failure and a caller that sees it should say nothing more.
var ErrDryRun = errors.New("dry run: nothing was written")

func (core *Core) LaunchEditor(filename string, line int) {
	eargs := make([]string, len(core.EditorTemplate))
	copy(eargs, core.EditorTemplate)
	for i, v := range eargs {
		eargs[i] = strings.Replace(strings.Replace(v, "{filename}", filename, -1), "{linenum}", fmt.Sprintf("%d", line), -1)
	}
	cmnd := exec.Command(eargs[0], eargs[1:]...)
	//cmnd.Run() // and wait
	cmnd.Start()
}

// writePump pumps messages from the hub to the websocket connection.
//
// A goroutine running writePump is started for each connection. The
// application ensures that there is at most one writer to a connection by
// executing all writes from this goroutine.
/*
func (self *Core) writePump() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		self.conn.Close()
	}()
	for {
		select {
		case message, ok := <-self.Send:
			self.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				// The hub closed the channel.
				self.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}

			w, err := self.conn.NextWriter(websocket.TextMessage)
			if err != nil {
				return
			}
			w.Write(message)

			// Add queued chat messages to the current websocket message.
			n := len(self.Send)
			for i := 0; i < n; i++ {
				w.Write(newline)
				w.Write(<-self.Send)
			}

			if err := w.Close(); err != nil {
				return
			}
		case <-ticker.C:
			self.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := self.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}
*/

func (self *Core) SendData(data []byte) {
	self.Send <- data
}

func (self *Core) Start() {
	/*
		self.Messages = make(chan string)
		self.Send = make(chan []byte)
		go func() {
			self.readPump()
		}()
		go func() {
			self.writePump()
		}()
	*/
}
