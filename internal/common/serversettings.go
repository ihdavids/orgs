package common

import (
	//"crypto/sha1"
	"crypto/rand"
	//"crypto/rsa"
	b64 "encoding/base64"
	"fmt"
	"log"
	mrand "math/rand"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const KBAD_SALT = "THIS IS A DEFAULT SALT DO NOT USE THIS! SET YOUR OWN"

// AttachSettings is where a heading's own files are kept and what is done to
// the heading when it gets one.
//
// The defaults are org-attach's own, so a database orgs attaches to is one
// emacs can read and the other way round.
// LogSettings is what orgs writes down when a heading changes state - org's
// org-log-done, org-log-repeat and org-log-into-drawer, under those names.
//
// Every field is a string rather than a bool because org's own settings are
// three-valued: not at all, a timestamp, or a timestamp and a note. A bool
// could not say the third thing and would have to grow a second setting beside
// it to do so.
type LogSettings struct {
	Done          string `yaml:"done"`
	Repeat        string `yaml:"repeat"`
	IntoDrawer    string `yaml:"intoDrawer"`
	States        bool   `yaml:"states"`
	RepeatToState string `yaml:"repeatToState"`
}

type AttachSettings struct {
	// The root of the attachment store, relative to the first orgDir. A
	// heading's folder is this, then its id split two characters deep.
	// "data" when empty, which is what org-attach-id-dir is.
	Dir string `yaml:"dir"`
	// The tag put on a heading the first time something is attached to it.
	// "ATTACH" when empty, which is what org-attach-auto-tag is; set it to
	// "-" to tag nothing.
	Tag string `yaml:"tag"`
	// The biggest single upload to take, in megabytes. 64 when unset.
	MaxMb int `yaml:"maxMb"`
}

// VoiceSettings is what a voice note needs: where the transcription service
// is, what it should transcribe with, and where the recording and the heading
// it becomes are put.
//
// Orgs transcribes nothing itself. It hands the recording to a go-whisper
// server over its own http api and files what comes back, which is what keeps
// the model, the hardware it runs on and the org side of this independent of
// one another.
type VoiceSettings struct {
	// The models directory. Naming one is what turns voice on: orgs starts a
	// gowhisper of its own against it and looks after it for as long as the
	// server runs. Left empty, orgs talks to whatever is already at Url.
	Models string `yaml:"models"`
	// The port to run it on. Also where orgs looks for it, so a server started
	// by hand on the same port is adopted rather than duplicated.
	Port int `yaml:"port"`
	// The gowhisper binary. Found on PATH, and in a few of the usual places,
	// when this is empty.
	Bin string `yaml:"bin"`
	// Let whisper use the GPU. On unless this says otherwise.
	Gpu *bool `yaml:"gpu"`
	// Anything else to put on the gowhisper command line.
	Args []string `yaml:"args"`
	// Where go-whisper is listening, for a server orgs does not start. Its api
	// lives under /api/whisper there. Worked out from Port when left empty.
	Url string `yaml:"url"`
	// The model id to transcribe with. Empty means ask the server for its
	// models and take the first - right for a machine with one installed.
	Model string `yaml:"model"`
	// A two letter language code, or empty to let whisper work it out.
	Language string `yaml:"language"`
	// Where recordings are kept, relative to the first orgDir, so that a
	// note's audio sits in the org database beside the heading linking to it.
	Dir string `yaml:"dir"`
	// Seconds to wait for a transcription. A long take on a large model is
	// minutes, so this is not the usual http timeout.
	Timeout int `yaml:"timeout"`
	// The largest single recording that will be accepted, in megabytes.
	MaxMb int `yaml:"maxMb"`
	// Tags put on every voice note heading.
	Tags []string `yaml:"tags"`
	// Where a voice note is filed when the client does not say. Same shape as
	// a capture template's target.
	Target Target `yaml:"target"`
}

// LanguageToolSettings is a LanguageTool server for worg's writing mode
// (internal/app/orgs/languagetool.go): one orgs starts and stops, from an
// unzipped LanguageTool or a docker image, or one somebody else runs (Url).
// The browser reaches it through orgs (/languagetool/check), so it can
// listen on localhost only.
type LanguageToolSettings struct {
	// Start one with the server.
	Enabled bool `yaml:"enabled"`
	// The port it listens on, and where orgs looks for one already running.
	// 8082 because whisper's default is 8081.
	Port int `yaml:"port"`
	// An unzipped LanguageTool (the folder holding languagetool-server.jar).
	// Run with java when set; docker is used when it is empty.
	Path string `yaml:"path"`
	// The docker image run when Path is empty.
	Docker string `yaml:"docker"`
	// The java to run Path with.
	Java string `yaml:"java"`
	// A folder of LanguageTool's n-gram data (holding en/, de/...), for the
	// confusion rules (their/there). Optional and large.
	Ngrams string `yaml:"ngrams"`
	// Extra arguments for java (before -cp: -Xmx2g), and for the server or
	// docker run (after the rest).
	JavaArgs  []string `yaml:"javaArgs"`
	ExtraArgs []string `yaml:"extraArgs"`
	// A LanguageTool orgs does not start: only proxied to.
	Url string `yaml:"url"`
}

// AssistantSettings is the writing assistant in worg's writing mode
// (internal/app/orgs/assistant.go): which AI backends it may use and the keys
// for them. The keys stay on the server; the browser only ever talks to orgs.
type AssistantSettings struct {
	// The backend worg uses unless the writer picks another: claude, chatgpt,
	// gemini or claudecode. "off" turns the assistant off for everyone. Empty
	// takes the first one that has a key.
	Backend string           `yaml:"backend"`
	Claude  AssistantBackend `yaml:"claude"`
	ChatGPT AssistantBackend `yaml:"chatgpt"`
	Gemini  AssistantBackend `yaml:"gemini"`
	// Claude through the Claude Code command on the server's machine, signed
	// in with a Claude subscription (internal/app/orgs/assistantcode.go).
	// Off unless enabled; with ollama, the backends that can read and edit
	// files.
	ClaudeCode AssistantBackend `yaml:"claudecode"`
	// A local model through Ollama (internal/app/orgs/ollama.go), which orgs
	// can install, start and fill with models from worg. Off unless enabled.
	Ollama OllamaSettings `yaml:"ollama"`
	// Local models through OpenAI-compatible runtimes (llama.cpp, LM Studio,
	// MLX) that orgs can install and fill with models from worg, plus any
	// other such server named under servers (internal/app/orgs/localrt.go).
	// Off unless enabled.
	Local LocalSettings `yaml:"local"`
	// The most of a file sent as context, in characters (default 400000).
	MaxContext int `yaml:"maxContext"`
}

// AssistantBackend is one AI service.
type AssistantBackend struct {
	// Leave it out of the list worg offers.
	Disabled bool `yaml:"disabled"`
	// The API key: the key itself, "env:NAME" for an environment variable,
	// or "keyring:NAME" for the OS keyring (service "orgs"). Empty reads the
	// service's usual variable (ANTHROPIC_API_KEY, OPENAI_API_KEY,
	// GEMINI_API_KEY); Claude also takes an `ant auth login` profile.
	ApiKey string `yaml:"apiKey"`
	// The model, else the backend's default (claude-opus-5-5, gpt-5, gemini-flash-latest).
	Model string `yaml:"model"`
	// Other models the writer may pick from in worg.
	Models []string `yaml:"models"`
	// A different endpoint: an OpenAI-compatible server (a local model, a
	// proxy) for chatgpt, Google's OpenAI-compatible endpoint or a proxy of
	// it for gemini, or a gateway for claude.
	Url string `yaml:"url"`
	// Claude only: how hard it thinks - low, medium, high, xhigh or max.
	Effort string `yaml:"effort"`
	// claudecode only: offer it at all (it is off by default), and the
	// claude command if it is not on the server's PATH.
	Enabled bool   `yaml:"enabled"`
	Command string `yaml:"command"`
	// chatgpt, gemini and local: let it use orgs's tools (OpenAI tool calls)
	// - read and edit the files the writer allows, and in the views, read
	// and change headings. On by default; false sends only the text.
	Tools *bool `yaml:"tools"`
}

// LocalSettings is the local backend: OpenAI-compatible runtimes on this
// machine that orgs installs, runs and fills with models. Its model is
// "runtime:name" (llamacpp:Qwen3-8B-Q4_K_M, mlx:mlx-community/Qwen3-8B-4bit).
type LocalSettings struct {
	AssistantBackend `yaml:",inline"`
	// The runtime worg offers first: llamacpp, lmstudio or mlx.
	Runtime string `yaml:"runtime"`
	// The context window, in tokens (default 16384): llama.cpp's -c when orgs
	// starts it, LM Studio's context_length when orgs loads a model.
	ContextLength int `yaml:"contextLength"`
	// The longest answer, in tokens (default 8192). MLX stops at 512 unless
	// told.
	MaxTokens int `yaml:"maxTokens"`
	// Let an administrator install runtimes from worg (default true).
	Download *bool `yaml:"download"`
	// Start a runtime when nothing answers at its url (default true; only for
	// a url on this machine).
	Serve    *bool                `yaml:"serve"`
	Llamacpp LocalRuntimeSettings `yaml:"llamacpp"`
	LMStudio LocalRuntimeSettings `yaml:"lmstudio"`
	MLX      LocalRuntimeSettings `yaml:"mlx"`
	// Other OpenAI-compatible servers orgs only talks to (vLLM, LocalAI,
	// Jan, llamafile...): never installed, started or given models.
	Servers []LocalServer `yaml:"servers"`
}

// LocalRuntimeSettings is one runtime of the local backend.
type LocalRuntimeSettings struct {
	// Leave it out of what worg offers.
	Disabled bool `yaml:"disabled"`
	// Where it answers (defaults: llamacpp http://127.0.0.1:8091, lmstudio
	// http://127.0.0.1:1234, mlx http://127.0.0.1:8092).
	Url string `yaml:"url"`
	// Its program, if not the one on the PATH or the copy orgs installed:
	// llama-server, lms, or mlx_lm.server.
	Command string `yaml:"command"`
	// Where orgs keeps the models it downloads (llamacpp and mlx; default
	// under the user cache).
	ModelDir string `yaml:"modelDir"`
	// llamacpp only: which build to install on Linux and Windows - cpu
	// (default), vulkan, or a name from the release such as cuda-12.8.
	Variant string `yaml:"variant"`
	// mlx only: the python to make its environment with (default python3).
	Python string `yaml:"python"`
}

// LocalServer is an OpenAI-compatible server the local backend only talks to.
type LocalServer struct {
	// Its name in worg, and the runtime part of its models' names.
	Name   string   `yaml:"name"`
	Url    string   `yaml:"url"` // up to /v1
	ApiKey string   `yaml:"apiKey"`
	Models []string `yaml:"models"` // else what /v1/models says
}

// OllamaSettings is the ollama backend: AssistantBackend's model, models,
// url (default http://127.0.0.1:11434), command (the ollama binary, else the
// PATH, Ollama.app, or the copy orgs installed) and enabled, and how orgs
// runs it.
type OllamaSettings struct {
	AssistantBackend `yaml:",inline"`
	// The context window asked for, in tokens (default 16384); worg may ask
	// for another per request. Also the server's OLLAMA_CONTEXT_LENGTH when
	// orgs starts it.
	ContextLength int `yaml:"contextLength"`
	// Start `ollama serve` when nothing answers at url (default true; only
	// for a url on this machine).
	Serve *bool `yaml:"serve"`
	// Let an administrator install Ollama from worg (default true): the
	// latest release from GitHub, into the user cache.
	Download *bool `yaml:"download"`
	// Where models are kept (OLLAMA_MODELS), when orgs starts it; empty is
	// Ollama's own (~/.ollama/models).
	ModelDir string `yaml:"modelDir"`
	// How long a model stays loaded after a request (Ollama's keep_alive,
	// e.g. 10m, 1h; -1 for always).
	KeepAlive string `yaml:"keepAlive"`
	// Thinking for models that can (true or false); unset is the model's
	// own default.
	Think *bool `yaml:"think"`
}

// HarperServerSettings runs Harper (https://github.com/automattic/harper) on
// the server for worg's checker (internal/app/orgs/harper.go): its own
// language server, harper-ls, started on the first check and kept running.
// For phones, which cannot spare the memory for Harper in the browser.
type HarperServerSettings struct {
	// Offer it at all.
	Enabled bool `yaml:"enabled"`
	// The harper-ls binary. Else harper-ls on PATH, else the one orgs
	// downloaded before, else (unless download is false) the release named by
	// Version from GitHub, kept under the user cache directory.
	Path     string `yaml:"path"`
	Download *bool  `yaml:"download"`
	Version  string `yaml:"version"`
}

type ServerSettings struct {
	/* SDOC: Settings
	* Orgs Keys
		There are 2 keys that will be generated
		if not provided by the system.
		#+BEGIN_SRC yaml
	  orgJWS: "this key is used to sign the JWT"
	  orgJWE: "This key is used to encrypt the JWT"
	  orgSalt: "Appended to the per user salt to help with rainbow tables"
		#+END_SRC
		EDOC */
	//OrgJWS  string `yaml:"orgJWS"`
	//OrgJWS  *rsa.PrivateKey `yaml:"orgJWS"`
	OrgJWS      string `yaml:"orgJWS"`
	OrgJWE      string `yaml:"orgJWE"`
	OrgSalt     string `yaml:"orgSalt"`
	/* SDOC: Settings
	* Login Lifetime
		How long a login lasts before it has to be renewed. A Go duration,
		plus d for days and w for weeks; one hour when not set.
		#+BEGIN_SRC yaml
	  tokenExpiry: "8h"     # or "30m", "7d", "2w", "1d12h"
		#+END_SRC
		The command line renews its token on its own while the old one is still
		good, so this is mostly how long a token copied somewhere else stays
		useful - and how long a stolen one would.
	EDOC */
	TokenExpiry string `yaml:"tokenExpiry"`

	/* SDOC: Settings
	* Refresh Window
		How long after a login a token can still be renewed, even once it has
		run out. Each renewal starts the window again, so this is how long a
		client may go unused before it has to log in again. A duration as for
		tokenExpiry; 30 days when not set, "0" for no window (a token can only
		be renewed while it is still good).
		#+BEGIN_SRC yaml
	  refreshExpiry: "30d"
		#+END_SRC
		The command line renews before every command that talks to the server,
		so a laptop that was shut for a week still works without a login. A
		token that is stolen can be renewed for as long, too: keep this short
		on a server reachable from outside.
	EDOC */
	RefreshExpiry string `yaml:"refreshExpiry"`

	/* SDOC: Settings
	* Orgs Keystore
		Orgs has various ways of storing credentials. You need something to protect your
		data. By default the yaml keystore is just a file with usernames and creds.
		Other keystores are possible.
		#+BEGIN_SRC yaml
	  keystore: "path to yaml file"
		#+END_SRC

		A relative path is taken relative to this configuration file. Until you
		set this, the only account that exists is admin/default and the server
		says so loudly on every startup. Add accounts with =orgs user add=; see
		"Users and the keystore" for the whole of it.
		EDOC */
	Keystore string `yaml:"keystore"`

	// Configuration options
	ServePath string `yaml:"servepath"`
	Port      int    `yaml:"port"`
	TLSPort   int    `yaml:"tlsport"`
	ServerCrt string `yaml:"servercrt"`
	ServerKey string `yaml:"serverkey"`
	/* SDOC: Settings
	* Org Dirs
		A list of directories containing your org files
		#+BEGIN_SRC yaml
	  orgDirs:
	    - "/Users/me/dev/gtd"
		#+END_SRC
		EDOC */
	OrgDirs      []string `yaml:"orgDirs"`
	CanFailWatch bool     `yaml:"canWatchFail"`
	/* SDOC: Settings
	* Use Project Tag
		How should we define a project. If this is set a project
		is defined as a heading with a :PROJECT: tag on it.

		#+BEGIN_SRC yaml
	  useProjectTag: true
		#+END_SRC

		If this is false then a project is defined to be a headline
		that has a child headline that has a status on it.

		#+BEGIN_SRC org
	  * Project
	  ** TODO This task makes it a project
		#+END_SRC
		EDOC */
	UseTagForProjects bool   `yaml:"useProjectTag"`
	AllowHttp         bool   `yaml:"allowHttp"`
	AllowHttps        bool   `yaml:"allowHttps"`
	NoAuth            bool   `yaml:"noAuth"`
	// Refuse a login that arrives as a cleartext password rather than as a
	// hash. Off by default: a client older than the hashing would be locked
	// out, and there is no way to know from here what is talking to this
	// server. Turn it on once everything has been rebuilt - the server names
	// each cleartext login in its log until then.
	RequireHashedLogin bool `yaml:"requireHashedLogin"`
	/* SDOC: Settings
	* Localhost Only
		Serve this machine and nothing else. The http and https listeners
		bind to 127.0.0.1 (and ::1) instead of every interface, and any
		request that does not come from this machine, or that names some
		other host in its Host header, is refused with a 403.

		#+BEGIN_SRC yaml
	  server:
	    localhostOnly: true
		#+END_SRC

		The Host check is what stops another web site from reaching the
		server through your browser by pointing its own name at 127.0.0.1
		(DNS rebinding). Names under =.localhost= are accepted. Off by
		default. A reverse proxy on the same machine still gets through,
		because its requests come from localhost, so leave this off or
		check the proxy if you mean to publish orgs through one.
		EDOC */
	LocalhostOnly bool `yaml:"localhostOnly"`
	/* SDOC: Settings
	* Https Only
		Serve https and nothing else: the plain http listener on =port= is
		not started, so nothing - a login, a token, a note - can cross the
		wire unencrypted, even on this machine.

		#+BEGIN_SRC yaml
	  server:
	    allowHttps: true
	    httpsOnly: true
	    tlsport: 8010
	    servercrt: "server.crt"
	    serverkey: "server.key"
		#+END_SRC

		It needs =allowHttps= and a certificate. =orgs cert= makes a
		self-signed one for this machine (=localhost=, =127.0.0.1=, =::1=)
		at =servercrt= / =serverkey=. Off by default. =orgs -local= is not
		affected: it serves itself over http on the loopback, for one command.
		EDOC */
	HttpsOnly bool `yaml:"httpsOnly"`
	DefaultTodoStates string `yaml:"defaultTodoStates"`
	/* SDOC: Settings
	* Checkbox Mark
		The letter a ticked checkbox is written with: =X= (org's own, the
		default) or =x=. Both are read as ticked everywhere, in the editors,
		the exporters and the counts; this only says which one a tick writes.
		A list that already has a ticked box keeps the letter it uses, so a
		file written by hand in one style stays in it. worg's editor asks the
		server (=GET /editor/settings=); VS Code has its own =org.checkboxMark=.
		#+BEGIN_SRC yaml
	  server:
	    checkboxMark: x
		#+END_SRC
		EDOC */
	CheckboxMark string `yaml:"checkboxMark"`
	/* SDOC: Settings
	* TODO Dependencies
		Org's =org-enforce-todo-dependencies= and
		=org-enforce-todo-checkbox-dependencies=. With the first, a heading
		cannot be marked done while a child heading is still open, or, under a
		parent with an =ORDERED= property, while a sibling above it is. With the
		second, not while a checkbox in its own text is unticked. A heading
		with =:NOBLOCKING: t= is never held back. The refusal names what is in
		the way; a client can still insist (=Force=, as Emacs's =C-u C-u C-u
		C-c C-t=). Off by default, as in org.
		#+BEGIN_SRC yaml
	  server:
	    enforceTodoDependencies: true
	    enforceCheckboxDependencies: true
		#+END_SRC
		EDOC */
	// Properties a query takes from the headings above and the file's
	// #+PROPERTY: lines (org-use-property-inheritance): names, or "*" for
	// all. CATEGORY always is.
	PropertyInheritance []string `yaml:"propertyInheritance"`
	EnforceTodoDependencies     bool `yaml:"enforceTodoDependencies"`
	EnforceCheckboxDependencies bool `yaml:"enforceCheckboxDependencies"`
	DefaultNextStates string `yaml:"defaultNextStates"`
	TemplatePath      string `yaml:"templatePath"`
	/* SDOC: Settings
	* Dnd Paths
		Where the dnd module looks for ruleset yaml modules (extra races,
		classes, backgrounds, spells or whole homebrew rulesets). The built in
		SRD data is always loaded first, these directories are merged on top.

		#+BEGIN_SRC yaml
	  dndPaths:
	    - "/Users/me/dnd/homebrew"
		#+END_SRC

		When this is empty the module still searches =<templatePath>/dnd=,
		=./templates/dnd= (or, when neither exists, the dnd folder built into
		the binary) and =~/.orgs/dnd=.
		EDOC */
	DndPaths []string `yaml:"dndPaths"`
	/* SDOC: Settings
	* Cosmere Paths
		Folders of yaml read on top of the Cosmere RPG's built in data (the free
		starter rules' paths, talents, gear and adversaries). This is where talents,
		adversaries and gear from your own handbooks go: a file's kind is the last word
		of its name (=my-talents.yaml=, =stormlight-adversaries.yaml=), and an entry
		with the id of a built in one replaces it.

		#+BEGIN_SRC yaml
	  cosmerePaths:
	    - "/Users/me/rpg/cosmere"
		#+END_SRC

		=~/.orgs/cosmere= is read too when it exists.
		EDOC */
	CosmerePaths []string `yaml:"cosmerePaths"`
	/* SDOC: Settings
	* Update Check
		GET /version tells a client (the vscode plugin, =orgs version=) which
		version this server is and whether a newer release is out. To know
		that, the server asks github for the latest release of ihdavids/orgs,
		at most every six hours. Turn the question off with:

		#+BEGIN_SRC yaml
	  noUpdateCheck: true
		#+END_SRC
		EDOC */
	NoUpdateCheck bool `yaml:"noUpdateCheck"`
	/* SDOC: Settings
	* Protocol Projects
		Where an org-protocol =open-source= link finds the file a published
		page was made from: org's =org-protocol-project-alist=. A page under
		=baseUrl= is looked for under =workingDirectory=, with =onlineSuffix=
		swapped for =workingSuffix=; a url ending in a slash is its =index=.

		#+BEGIN_SRC yaml
	  protocolProjects:
	    - baseUrl: https://example.com/notes/
	      workingDirectory: ~/notes
	      onlineSuffix: .html
	      workingSuffix: .org
		#+END_SRC
		EDOC */
	ProtocolProjects []ProtocolProject `yaml:"protocolProjects"`
	/* SDOC: Settings
	* Dnd Session Path
		Where play session logs are written. Starting a session from a
		character sheet creates a dated org file in this folder and every roll
		you make and note you take is appended to it.

		#+BEGIN_SRC yaml
	  dndSessionPath: "/Users/me/dev/gtd/dndsessions"
	  dndSessionTemplate: "dndsession.tpl"
		#+END_SRC

		A relative path is taken relative to your first orgDir, and when the
		setting is left out entirely the folder is =<orgDir>/dndsessions=. Keep
		it inside an orgDir so that the sessions land in your org database and
		can be searched, agenda'd and archived like everything else.
		EDOC */
	DndSessionPath     string `yaml:"dndSessionPath"`
	/* SDOC: Settings
	* Dnd Shared Path
		A folder of tokens and pictures every map can use, beside each map's own:
		its =tokens= folder (subfolders are categories, =tokens.json= marks large
		ones) and its =images= folder, as a map's own are laid out. The map
		viewer lists a map's own first, then these.

		#+BEGIN_SRC yaml
	  dndSharedPath: "/Users/me/dev/gtd/dnd/common"
		#+END_SRC

		A relative path is taken relative to your first orgDir; =~= is your home.
		Left out, there is no shared folder.

		It may also be a list of folders, all of them shared:

		#+BEGIN_SRC yaml
	  dndSharedPath:
	    - "/Users/me/dev/gtd/dnd/common"
	    - "/Users/me/dev/gtd/dnd"
		#+END_SRC

		Their tokens, tiles and pictures are listed in that order, all with
		paths starting =@shared/=; a path found in two of them is the first's.
		A token made for every map goes into the first, and so do the sound
		board's and the music's folders when =dndSoundPath= and =dndMusicPath=
		are left out.
		EDOC */
	DndSharedPath PathList `yaml:"dndSharedPath"`
	/* SDOC: Settings
	* Dnd Sound Path
		Where the DM screen's sound board finds sounds (subfolders are
		categories; zip, 7z, rar and tar archives are read as folders), and
		where a sound played from the web is kept, under =cache/=.

		#+BEGIN_SRC yaml
	  dndSoundPath: "/Users/me/dev/gtd/dnd/common/sounds"
		#+END_SRC

		A relative path is taken relative to your first orgDir; =~= is your
		home. Left out, it is =sounds= in the shared folder (=dndSharedPath=),
		and without that there is none.
		EDOC */
	DndSoundPath string `yaml:"dndSoundPath"`
	/* SDOC: Settings
	* Dnd Music Path and Spotify
		Where the DM screen's music finds tracks: subfolders are albums (play
		one whole), and zip, 7z, rar and tar archives are read as folders.
		Every audio format plays (the ones a browser does not know are turned
		into Ogg Opus with ffmpeg). Left out, it is =music= in the shared folder
		(=dndSharedPath=).

		On a Mac with the Spotify app, the music can also be Spotify's: orgs
		plays, pauses and skips it in the app (AppleScript, nothing to set up).
		Searching Spotify and listing your playlists needs Spotify's Web API:
		make an app at https://developer.spotify.com/dashboard (any name), add
		the redirect URI orgs shows (=http://127.0.0.1:<port>/dnd/music/spotify/callback=),
		put its client id here, and connect once from the music panel. No secret
		is kept: the sign in is PKCE, and its token is kept in your user config
		folder (=orgs/spotify.json=, readable by you only).

		#+BEGIN_SRC yaml
	  dndMusicPath: "/Users/me/dev/gtd/dnd/common/music"
	  spotifyClientId: "0123456789abcdef0123456789abcdef"
	  spotifyRedirect: ""   # only to use another than http://127.0.0.1:<port>/dnd/music/spotify/callback
		#+END_SRC
		EDOC */
	DndMusicPath    string `yaml:"dndMusicPath"`
	SpotifyClientId string `yaml:"spotifyClientId"`
	SpotifyRedirect string `yaml:"spotifyRedirect"`
	DndSessionTemplate string `yaml:"dndSessionTemplate"`
	DayPageTemplate    string `yaml:"dayPageTemplate"`
	/* SDOC: Settings
	* Day Page
		The day page system has a number of settings that can be used to control
		its behaviour.

		The first and most important is where your daypages should be generated
		This should be a folder inside your orgDirs.
		#+BEGIN_SRC yaml
	  dayPagePath: "/Users/me/dev/gtd/worklog"
		#+END_SRC
		EDOC */
	DayPagePath          string      `yaml:"dayPagePath"`
	DayPageMode          string      `yaml:"dayPageMode"`
	DayPageModeWeekDay   string      `yaml:"dayPageModeWeekDay"`
	DayPageMaxSearchBack int         `yaml:"dayPageMaxSearch"`
	Plugins              []PluginDef `yaml:"plugins"`
	/* SDOC: Settings
	* Enabled Exporters, Plugins, Updaters
		The list of enabled exporter modules
		#+BEGIN_SRC yaml
		exporters:
	    - name: "gantt"
	    - name: "mermaid"
	    - name: "mindmap"
	    - name: "html"
	      props:
	        fontfamily: "Underdog"
	    - name: "revealjs"
	    - name: "impressjs"
	    - name: "latex"
		#+END_SRC

		The same is true for updaters and plugins.
		You must explicitly enable the modules you wish
		to be active in your orgs installation for them to be available.
		EDOC */
	Exporters        []ExportDef       `yaml:"exporters"`
	Updaters         []UpdaterDef      `yaml:"updaters"`
	CaptureTemplates []CaptureTemplate `yaml:"captureTemplates"`
	AccessControl    string            `yaml:"accessControl"`
	// These specify a valid set of org files that can be searched for valid
	// refile targets
	RefileTargets []string `yaml:"refileTargets"`

	/* SDOC: Settings
	* Go Links
		Where =orgs gocap= files a link, and the heading it goes under. Both
		are optional; these are the defaults.

		#+BEGIN_SRC yaml
		server:
		  goLinksFile:    "links.org"
		  goLinksHeading: "Links"
		#+END_SRC

		The file is relative to the first of the orgDirs. It is the built in
		=GoLink= capture template's target, so a capture template of your own
		called =GoLink= replaces the whole thing.
	EDOC */
	GoLinksFile    string `yaml:"goLinksFile"`
	GoLinksHeading string `yaml:"goLinksHeading"`
	/* SDOC: Settings
	* Checklists
		Where =orgs list new= files a new checklist, and the heading it goes
		under. Both are optional; these are the defaults.

		#+BEGIN_SRC yaml
		server:
		  checklistsFile:    "inbox.org"
		  checklistsHeading: "Checklists"
		#+END_SRC

		The file is relative to the first of the orgDirs. It is meant as an
		inbox: refile a list somewhere better once it has earned a home, and
		=orgs list= still finds it, since it looks for checkboxes everywhere.
		It is the built in =Checklist= capture template's target, so a capture
		template of your own called =Checklist= replaces the whole thing.
	EDOC */
	ChecklistsFile    string `yaml:"checklistsFile"`
	ChecklistsHeading string `yaml:"checklistsHeading"`
	/* SDOC: Settings
	* Link Protocols
		Teach orgs your own link protocols. A link written =[[jira:ABC-123]]=
		(or =jira://ABC-123=) is then followed wherever you say: either to a
		real url, or by running a tool of yours on it.

		#+BEGIN_SRC yaml
		server:
		  linkProtocols:
		    jira:
		      urlPrefix: "https://mycompany.atlassian.net/browse/"
		    wiki:
		      url: "https://wiki.me.com/pages/{{path}}/view"
		    rdar:
		      cmd: "mytool --open {{link}}"
		    ticket:
		      cmd: "tkt show"
		      withProtocol: true
		#+END_SRC

		- =urlPrefix= replaces the protocol: =jira:ABC-123= becomes
		  =https://mycompany.atlassian.net/browse/ABC-123=.
		- =url= splices the link into a url, for when it does not go at the end.
		- =cmd= is a command line to run. ={{link}}= is the whole link,
		  protocol included; ={{path}}= is what comes after the protocol. With
		  neither, the path is added as the last argument, or the whole link
		  when =withProtocol= is set.

		The server works out where a link goes and hands it back
		(=GET /links/resolve=, and =Open= / =Command= on =/links/all=); a
		command is run by the client following the link, never by the server.
		=orgs go= follows them, and =orgs go jira:ABC-123= follows a link typed
		straight in.
	EDOC */
	LinkProtocols map[string]LinkProtocol `yaml:"linkProtocols"`
	/* SDOC: Settings
	* Voice Notes
		Recording and transcription. Orgs does not transcribe anything itself -
		it runs a [[https://github.com/mutablelogic/go-whisper][go-whisper]]
		server, hands it the recording, and files what comes back as an org
		heading.

		Two settings turn the whole thing on: where the models are, and the port
		to run whisper on.

		#+BEGIN_SRC yaml
	  voice:
	    models: "/Users/me/whisper/models"
	    port: 8081
		#+END_SRC

		With those, orgs starts =gowhisper= itself when the server starts and
		stops it when the server stops. The binary is looked for on your PATH
		and in the usual places; =bin= says where it is when it is somewhere
		else. Something already listening on that port is adopted rather than
		started again, so a whisper you run by hand still works.

		Everything else has a default worth leaving alone:

		#+BEGIN_SRC yaml
	  voice:
	    models: "/Users/me/whisper/models"
	    port: 8081
	    bin: "/usr/local/bin/gowhisper"   # when it is not on PATH
	    gpu: true                          # let whisper use the GPU
	    args: []                           # anything else for its command line
	    url: "http://otherbox:8081"        # a whisper orgs does not start
	    model: "ggml-medium-q5_0"          # empty asks the server for its first
	    language: "en"                     # empty lets whisper detect it
	    dir: "audio"                       # recordings, relative to your orgDir
	    timeout: 600                       # seconds to wait for a transcription
	    maxMb: 64                          # the largest single recording
	    tags:
	      - "voice"
	    target:
	      type: "file+headline"
	      filename: "inbox.org"
	      id: "Voice Notes"
		#+END_SRC

		=model= is the model id to transcribe with - when it is empty orgs asks
		the server what it has and uses the first, which is right for a machine
		with one model installed and wrong as soon as there are two.

		=dir= is where recordings are kept, relative to your first orgDir, so
		that a note's audio sits in the org database beside the heading that
		links to it. =timeout= is how long to wait for a transcription - a long
		take on a large model is minutes, not seconds.

		=target= is where a voice note is filed when the client does not say,
		and takes the same shape as a capture template's target. =tags= are put
		on every voice note heading.
		EDOC */
	Voice VoiceSettings `yaml:"voice"`
	/* SDOC: Settings
	* LanguageTool
		A [[https://languagetool.org][LanguageTool]] server for the spelling and
		grammar checker in worg's writing mode. Turn it on and orgs starts one
		when the server starts and stops it when the server stops; worg then
		picks "The orgs server's own" in the checker menu, and its text goes to
		orgs and no further.

		From an unzipped LanguageTool ([[https://languagetool.org/download/LanguageTool-stable.zip][LanguageTool-stable.zip]], needs java 17 or later):

		#+BEGIN_SRC yaml
	  languageTool:
	    enabled: true
	    path: "~/tools/LanguageTool-6.6"   # holds languagetool-server.jar
		#+END_SRC

		Or with docker, when =path= is empty:

		#+BEGIN_SRC yaml
	  languageTool:
	    enabled: true
	    docker: "erikvl87/languagetool"    # the default image
		#+END_SRC

		Everything else:

		#+BEGIN_SRC yaml
	  languageTool:
	    enabled: true
	    port: 8082                          # where it listens (whisper has 8081)
	    java: "java"                        # the java to run path with
	    javaArgs: ["-Xmx2g"]                # for java, before -cp
	    ngrams: "~/tools/ngrams"            # n-gram data: their/there, to/too
	    extraArgs: []                       # for the server, or docker run
	    url: "http://otherbox:8010"         # one orgs does not start
		#+END_SRC

		Something already answering on the port is used rather than started
		again, so a LanguageTool you run by hand works too. =url= instead of
		=enabled= proxies to a server somebody else runs.
		EDOC */
	LanguageTool LanguageToolSettings `yaml:"languageTool"`
	/* SDOC: Settings
	* Writing Assistant
		An AI assistant in worg's writing mode: a pane down the left side of the
		editor to talk over the text with, ask for a rewrite of a passage, a
		critique, a synopsis or names, and put what comes back into the file.
		Three backends: Claude, ChatGPT and Gemini. The keys are kept here, on
		the server; the browser talks only to orgs.

		#+BEGIN_SRC yaml
	  assistant:
	    backend: claude                  # the default: claude, chatgpt, gemini, or off
	    claude:
	      apiKey: "keyring:anthropic"    # or "env:ANTHROPIC_API_KEY", or the key
	      model: claude-opus-5-5
	      models: [claude-sonnet-5-5, claude-haiku-4-5]
	      effort: medium                 # low, medium, high, xhigh, max
	    chatgpt:
	      apiKey: "env:OPENAI_API_KEY"
	      model: gpt-5
	      url: ""                        # an OpenAI-compatible server instead
	    gemini:
	      apiKey: "env:GEMINI_API_KEY"
	      model: gemini-flash-latest
	    local:                           # models on this machine, no key
	      enabled: true
	      runtime: llamacpp              # llamacpp, lmstudio or mlx
	      model: "llamacpp:Qwen3-8B-Q4_K_M"
	      contextLength: 16384
	      llamacpp: { variant: cpu }     # or vulkan, cuda-12.8 (Linux, Windows)
	      servers:                       # others orgs only talks to
	        - { name: vllm, url: "http://gpubox:8000/v1" }
		#+END_SRC

		=local= runs models through llama.cpp, LM Studio or MLX (Apple Silicon),
		each installed from worg's Local runtimes dialog: llama.cpp from its
		GitHub release, LM Studio by its own installer (llmster, the headless
		LM Studio), MLX into a python environment of its own. Models come from
		Hugging Face (llama.cpp's =.gguf= files, MLX's =safetensors=; nothing
		that runs code) or LM Studio's catalogue. Models are named
		=runtime:name=. With =tools= (on by default) a model can read and edit
		the files the writer allows, as =claudecode= and =ollama= can.
		=chatgpt= and =gemini= go through the same OpenAI-compatible tool loop
		(Gemini through Google's OpenAI-compatible endpoint), with tools on
		unless =tools: false=; their =url= is an OpenAI-compatible base.

		A backend with no key is offered as not set up. =backend: off= turns the
		assistant off for everyone; =disabled: true= on one hides just that one.
		With no =apiKey= each reads its usual environment variable, and Claude
		also an =ant auth login= profile. A keyring key is stored with
		=security add-generic-password -s orgs -a anthropic -w= on a Mac.
		=maxContext= caps how much of a file is sent (characters, default
		400000).
		EDOC */
	Assistant AssistantSettings `yaml:"assistant"`
	/* SDOC: Settings
	* Harper
		[[https://github.com/automattic/harper][Harper]] for writing mode's checker, run on the server rather than in
		the browser: for phones and small tablets, which cannot spare the memory
		Harper needs in a page. worg's Harper settings pick where it runs.

		#+BEGIN_SRC yaml
	  harper:
	    enabled: true
	    path: ""          # harper-ls; empty: on PATH, else downloaded once
	    download: true    # fetch harper-ls from GitHub when there is none
	    version: 2.13.0   # the release to fetch, the same as worg's
		#+END_SRC

		orgs runs Harper's own language server, =harper-ls=, the first time a
		check asks for it, and keeps it running. With no =path= and none on the
		=PATH=, the release for this machine is downloaded from GitHub once into
		the user cache directory (=orgs/harper-ls-<version>/=). =brew install harper=
		or =cargo install harper-ls= work as well.
		EDOC */
	Harper HarperServerSettings `yaml:"harper"`
	/* SDOC: Settings
	* Attachments

		Files that belong to a heading - a pdf, a photograph of a whiteboard, a
		spreadsheet somebody sent - kept the way org-attach keeps them.

		#+BEGIN_SRC yaml
		attach:
		  dir: "data"
		  tag: "ATTACH"
		  maxMb: 64
		#+END_SRC

		Nothing here is required; every value above is the default.

		=dir= is where a heading's folder is made, relative to your first
		orgDir. A heading's folder is that directory, then the first two
		characters of its =:ID:=, then the rest of it - =data/8f/3c1a20-.../= -
		which is exactly what emacs' org-attach does, so a database written by
		either is readable by the other.

		A heading can also name its own folder with a =:DIR:= property (or the
		older =:ATTACH_DIR:=), which is read relative to the org file that
		holds the heading. A heading with one of those does not need an =:ID:=
		and will not be given one.

		=tag= is put on a heading the first time something is attached to it,
		so that =IsTask() && HasTags("ATTACH")= finds everything with a file on
		it. Set it to an empty string to tag nothing.

		=maxMb= is the biggest single upload that will be taken.
		EDOC */
	Attach AttachSettings `yaml:"attach"`
	/* SDOC: Settings
	* Encryption

		A heading tagged =:crypt:= whose body is ciphertext on disk - org-crypt's
		format exactly, so a heading encrypted here opens in emacs and one
		encrypted in emacs opens here.

		#+BEGIN_SRC yaml
		crypt:
		  key: ""             # a gpg key id. Empty means symmetric.
		  tag: "crypt"
		  bin: ""             # the gpg binary, found on PATH when empty
		  unlockSeconds: 0
		#+END_SRC

		Nothing here is required and there is nothing to turn on: if gpg is
		installed, =/crypt/*= works. =GET /crypt/config= says which mode it is
		in and how many tagged headings are still sitting in the clear.

		**What this protects, and what it does not.** It protects the file - a
		backup, a sync folder, a git remote, a stolen disk - and every part of
		this server that reads org files without going through the crypt
		endpoints: the search index, grep, the link graph, every exporter. None
		of them had to be taught to keep a secret, because there is no secret in
		what they read.

		It does not on its own protect against somebody who can reach the
		server. That is a question about who holds the key, which is why **the
		server holds no passphrase**: one arrives with the request that needs
		it, is handed to gpg down a pipe, and is forgotten.

		=key= is the arrangement worth having on a server other machines can
		reach. With a public key the server encrypts with no secret at all and
		**cannot decrypt**, whatever is done to it - decryption needs the
		private key, which lives where you keep it. A heading can name its own
		with a =:CRYPTKEY:= property, as org-crypt does.

		=unlockSeconds= holds a passphrase in memory for that long so it does
		not have to be retyped. It is off by default and is a number rather than
		a switch because it trades the property above away: for those seconds,
		reaching the server is enough.
		EDOC */
	Crypt CryptSettings `yaml:"crypt"`
	/* SDOC: Settings
	* Marking Something Done

		Org does three things when a heading reaches a DONE keyword, and orgs
		used to do none of them: it stamps =CLOSED:=, it writes a line saying
		which state the heading moved from and when, and - if the heading
		repeats - it moves the repeating date on instead of leaving the keyword
		sitting on DONE forever.

		These are the same three switches org has, under the same names, and
		they can be set here, per file with =#+STARTUP:=, or per heading with a
		=:LOGGING:= property. The narrowest one that says anything wins.

		#+BEGIN_SRC yaml
		log:
		  done: "time"          # none | time | note
		  repeat: "time"        # none | time | note
		  intoDrawer: "LOGBOOK" # a drawer name, or "" to write into the body
		  states: false         # log every state change, not only done ones
		  repeatToState: ""     # a keyword, "previous", or "" for the first one
		#+END_SRC

		=done= is org's =org-log-done=. =time= stamps =CLOSED:= and writes a
		=State "DONE" from "NEXT" [...]= line; =note= does the same and keeps a
		note with it; =none= does neither. =repeat= is =org-log-repeat= and says
		what to write when a repeating date moves on - a repeat is not a
		closure, so no =CLOSED:= is stamped and any existing one is taken off.

		=intoDrawer= is =org-log-into-drawer=. A name puts the lines in that
		drawer; empty writes them into the body as a plain list, which is what
		org does by default. It defaults to =LOGBOOK= here rather than to
		nothing, because the agenda's habit graph is built by reading those
		lines back out of =LOGBOOK= and can only work if that is where they go.

		=states= logs every change between keywords rather than only the ones
		into a DONE state. Per-keyword cookies in a =#+TODO:= line say the same
		thing for one keyword and always win: =NEXT(n!)= logs a timestamp on
		entering NEXT whatever =states= says, and =WAITING(w@)= keeps a note.

		=repeatToState= is =org-todo-repeat-to-state=: which keyword a repeating
		heading goes back to. Empty means the first keyword of the sequence,
		which is what org does; =previous= means whichever state it was in
		before it was marked done; anything else is used as the keyword.

		At the file level, the =#+STARTUP:= words org defines all work:
		=logdone=, =nologdone=, =lognotedone=, =logrepeat=, =nologrepeat=,
		=lognoterepeat=, =logdrawer= and =nologdrawer=. So does
		=#+PROPERTY: LOG_INTO_DRAWER=, and a heading's own =:LOG_INTO_DRAWER:=
		or =:LOGGING:= property.
		EDOC */
	Log LogSettings `yaml:"log"`
	/* SDOC: Settings
	* Column View

		=#+COLUMNS:= is org's way of saying "show me these properties as a table",
		and the part that makes it more than a table is that a column may ask for
		a total: =%EFFORT{:}= makes a project heading show the effort of
		everything under it.

		#+BEGIN_SRC yaml
		columns:
		  default: "%ITEM %TODO %PRIORITY %TAGS %EFFORT{:} %CLOCKSUM"
		#+END_SRC

		This is used only for a file that does not declare a =#+COLUMNS:= line of
		its own; one that does gets exactly what it asked for. The built-in
		default is org's own columns (=%ITEM %TODO %PRIORITY %TAGS=, without
		org's terminal widths so worg shares the screen between them) with
		=%EFFORT{:} %CLOCKSUM= added, because adding effort up is the thing this
		view exists for and nearly no file declares a columns line.
		EDOC */
	Columns ColumnSettings `yaml:"columns"`
	/* SDOC: Settings
	* Running Source Blocks

		Orgs can run the =#+BEGIN_SRC= blocks in your files and hand the result
		back - what org calls babel. It is **off unless you turn it on**, and
		that is deliberate: a source block is somebody else's program, the
		server may be reachable from anything on your network, and =noAuth= is a
		setting people use. Reading your files and running them are different
		promises.

		#+BEGIN_SRC yaml
		babel:
		  enable: true
		  languages: ["python", "sh", "emacs-lisp"]
		  timeout: 30
		#+END_SRC

		=languages= is an allow list. Empty means every language orgs knows how
		to run, which is the shorter way of saying yes to all of them. The
		names are the ones you write after =#+BEGIN_SRC=, and the aliases go
		with them - allowing =python= allows =py= too.

		=timeout= is in seconds and is a wall clock limit on one block, so a
		loop that never ends costs half a minute rather than the server.

		=commands= replaces how a language is run, for an interpreter that is
		not on the path or one orgs does not know:

		#+BEGIN_SRC yaml
		babel:
		  enable: true
		  commands:
		    python: ["/usr/local/bin/python3.12"]
		    julia: ["julia", "--startup-file=no"]
		#+END_SRC

		The code is handed to the command on standard input.
	EDOC */
	Babel BabelSettings `yaml:"babel"`
	// Citations ([cite:@key]): bibliographies for every file, and the
	// processor when a file has no #+cite_export: (internal/app/orgs/cite.go).
	Citations CitationSettings `yaml:"citations"`
	/* SDOC: Settings
	* Transclusion
		=#+transclude: [[id:...]]= lines drawn as the heading (or file, or lines)
		they name, in worg, every export and the VS Code preview, with worg's
		edits written back into the source. Off by default; worg's settings menu
		and =orgs transclude on|off= turn it on and off without editing this.

		#+BEGIN_SRC yaml
		transclusion:
		  enable: true
		  depth: 3      # transclusions inside transcluded text, how deep (default 3)
		#+END_SRC
	EDOC */
	Transclusion TransclusionSettings `yaml:"transclusion"`
	/* SDOC: Settings
	* Optional Features
		Org packages orgs does the work of, each off until turned on: worg's
		settings menu, =orgs features NAME on|off= and VS Code's
		=Org: Turn orgs Features On or Off= write this block for you.

		#+BEGIN_SRC yaml
		features:
		  checklistReset: true  # org-checklist: :RESET_CHECK_BOXES: t on a repeating heading
		  edna: true            # org-edna: TRIGGER and BLOCKER properties
		  noter: true           # org-noter: notes on a PDF, page by page
		  remark: true          # org-remark: highlights and margin notes
		  expiry: true          # org-expiry: :EXPIRY: dates
		  autoArchive: true     # archive headings done longer ago than autoArchive.after
		#+END_SRC
	EDOC */
	Features FeatureSettings `yaml:"features"`
	/* SDOC: Settings
	* Expiry and Auto Archive
		What happens to a heading whose =:EXPIRY:= has passed (=features:
		expiry:=), and to one finished longer ago than =after= (=features:
		autoArchive:=). Both are looked at every =every= (default 1h) and on
		=orgs expire=.

		#+BEGIN_SRC yaml
		expiry:
		  handler: archive   # archive (default), sibling, tag (adds :ARCHIVE:) or keyword
		  keyword: EXPIRED   # the keyword the keyword handler writes
		  wait: ""           # an EXPIRY for headings with CREATED and none of their own, e.g. +30d
		  every: 1h
		autoArchive:
		  after: 30d         # since CLOSED (or the last state change into a done keyword)
		  mode: archive      # archive (default), sibling or tag
		  query: ""          # only headings this query also finds
		#+END_SRC

		A heading (or a file, through =#+PROPERTY:=) can say otherwise:
		=:AUTO_ARCHIVE: nil= keeps it, =:AUTO_ARCHIVE: 7d= archives it sooner.
	EDOC */
	Expiry      ExpirySettings      `yaml:"expiry"`
	AutoArchive AutoArchiveSettings `yaml:"autoArchive"`
	/* SDOC: Settings
	* Remark
		Where =features: remark:= keeps its highlights: org-remark's
		marginalia file, relative to the first org directory unless absolute.

		#+BEGIN_SRC yaml
		remark:
		  notesFile: marginalia.org
		#+END_SRC
	EDOC */
	Remark RemarkSettings `yaml:"remark"`
	/* SDOC: Settings
* Latex Suite
		Where =features: latexSuite:= reads your own maths snippets, and what an
		html export draws maths with. Every key is optional.

		#+BEGIN_SRC yaml
		latexSuite:
		  snippets: latex-snippets.org   # relative to the first org directory (orgs latex init writes it)
		  noBuiltin: false               # true: only your own snippets
		  katex: https://cdn.jsdelivr.net/npm/katex@0.16.11/dist   # where an html export loads KaTeX from; "off" for none
		#+END_SRC
	EDOC */
	LatexSuite LatexSuiteSettings `yaml:"latexSuite"`
	/* SDOC: Settings
	* Chef
		How =features: chef:= writes a recipe it fetches. Every key is
		optional.

		#+BEGIN_SRC yaml
		chef:
		  file: recipes.org      # where a recipe goes when no file is named (made if missing)
		  checkboxes: false      # ingredients as - [ ] (org-chef writes plain - items)
		  noRecord: false        # leave out :RECORD: recipe (the records browser then skips them)
		  noPictures: false      # keep the picture's url instead of saving it in images/recipes/
		#+END_SRC
	EDOC */
	Chef ChefSettings `yaml:"chef"`
	/* SDOC: Settings
* Media DB
	For =features: mediaDb:= (books, films, shows, games and albums looked
	up and filed as headings). Every key is optional: books (Open Library),
	albums (MusicBrainz) and the Wikidata / Wikipedia fallback need no key.
	A key is written as it is, as =env:NAME= or as =keyring:NAME=.

	#+BEGIN_SRC yaml
	mediaDb:
	  contact: you@example.com   # put in the User-Agent, as MusicBrainz and Wikipedia ask
	  language: en               # Wikipedia, Wikidata and TMDB answer in this language
	  noCovers: false            # link the cover's url instead of saving it in images/<kind>/
	  maxTags: 5                 # genres written as tags (0: the default 5; noTags: true for none)
	  keys:
	    tmdb: env:TMDB_KEY       # films and TV shows (a v3 key or a v4 read token)
	    googlebooks: env:GOOGLE_BOOKS_KEY
	    rawg: keyring:rawg
	    igdbClientId: ...        # IGDB is a Twitch application's id and secret
	    igdbClientSecret: keyring:igdb
	  urls:                      # point a service elsewhere (a mirror, a proxy)
	    openlibrary: https://openlibrary.org
	  kinds:
	    book:
	      file: books.org        # where new books go (default: the book collection, else media.org)
	      under: Reading list    # a heading in that file (title, a::b path)
	      capture: Book          # or: a capture template's target
	      sources: [openlibrary, googlebooks]
	      fields: [AUTHOR, PUBLISHED_DATE, ISBN, PAGES]   # only these (MEDIA_ID and STATUS always)
	      status: to read        # what a new one starts as
	    film: {file: films.org}
	#+END_SRC
EDOC */
	MediaDb MediaDbSettings `yaml:"mediaDb"`
	/* SDOC: Settings
* Hover previews
		For =features: hoverEditor:= (hover previews). Every key is optional.
		A web link's preview is its page's title, description and picture,
		read from the page's =<head>= by the server; =noWeb= stops that.

		#+BEGIN_SRC yaml
		hoverEditor:
		  noWeb: false          # web links show only their address; nothing is fetched
		  privateHosts: false   # let a preview fetch addresses on this machine or its network
		  timeout: 8s           # how long a page has to answer
		  userAgent: ""         # what the fetch says it is (default: orgs/<version> (link preview))
		#+END_SRC
	EDOC */
	HoverEditor HoverEditorSettings `yaml:"hoverEditor"`
	/* SDOC: Settings
	* Recur
		For =features: recur:= (org-recur): the days =|wkdy|= stands for,
		org-recur's =org-recur-weekday-recurrence=.

		#+BEGIN_SRC yaml
		recur:
		  weekdays: "mon,tue,wed,thu,fri"   # the default; "sun,mon,tue,wed,thu" for a Sunday-Thursday week
		#+END_SRC
	EDOC */
	Recur RecurSettings `yaml:"recur"`
	/* SDOC: Settings
	* Auto Link Title
		For =features: autoLinkTitle:= (org-cliplink): how a pasted web address is given its page's title.
		Every key is optional.

		#+BEGIN_SRC yaml
		autoLinkTitle:
		  rules:                    # cleanups per site, tried before the built-in ones
		    - host: example.com     # also www.example.com, docs.example.com
		      strip: [" \\| Example Docs$", "^Example: "]   # regular expressions, removed
		  ignore: [docs.google.com] # never fetched: a paste stays a plain url
		  allowPrivate: false       # true: fetch 127.0.0.1, 10/8, 192.168/16, localhost too
		  keepSiteName: false       # true: keep " - Site" when it is the page's own site name
		  noDefaultRules: false     # true: only your rules (no " - YouTube", "· GitHub")
		  noOembed: false           # true: never ask YouTube, Vimeo... for a video's title
		  oembed:                   # more oEmbed endpoints (the url is appended, escaped)
		    - host: example.tv
		      url: "https://example.tv/oembed?format=json&url="
		  cacheFor: 30d             # how long a title is kept (memory and the user cache dir)
		  timeout: 8s
		  userAgent: ""             # default: orgs/<version> (+https://github.com/ihdavids/orgs)
		#+END_SRC
	EDOC */
	AutoLinkTitle LinkTitleSettings `yaml:"autoLinkTitle"`
	/* SDOC: Settings
	* Clock Budget
		For =features: clockBudget:= (org-clock-budget): how many hours a day
		can be budgeted (org-clock-budget-daily-budgetable-hours, 12), which
		makes a week's budgetable hours 84; and whether a clock running past a
		heading's budget raises a notification (on unless =notify: false=; the
		clock-in answer still says so).

		#+BEGIN_SRC yaml
		clockBudget:
		  dailyHours: 12
		  notify: true
		#+END_SRC
	EDOC */
	ClockBudget ClockBudgetSettings `yaml:"clockBudget"`
	/* SDOC: Settings
	* Backlink Counts
		For =features: backlinkCounts:=: the
		count of links to each heading, shown beside it. =export: true= also
		writes the count after each linked-to heading in html exports (off by
		default, even with the feature on: a published page is read by people
		who cannot follow the links). =mentions: true= counts unlinked
		mentions in exports too.

		#+BEGIN_SRC yaml
		backlinkCounts:
		  export: false
		  mentions: false
		#+END_SRC
	EDOC */
	BacklinkCounts BacklinkCountsSettings `yaml:"backlinkCounts"`
	/* SDOC: Settings
	* Review (org-review)
		How =features: review:= reads and writes a heading's review dates.
		(=review:= is the weekly review wizard's block; this one is
		=orgReview:=.)

		#+BEGIN_SRC yaml
		orgReview:
		  delay: +1m          # the cadence of a heading with no REVIEW_DELAY (org-review-delay)
		  setsNext: always    # always, only-future or never (org-review-sets-next-date)
		  stamp: inactive     # inactive [2026-11-04 Wed] or active <2026-11-04 Wed>
		  unreviewed: false   # a heading that only inherits a REVIEW_DELAY is due too
		#+END_SRC
	EDOC */
	OrgReview OrgReviewSettings `yaml:"orgReview"`
	/* SDOC: Settings
	* Related notes
		For =features: related:=: headings
		like the one you are reading. The words engine needs nothing set.
		=embeddings:= adds an engine that asks a model what each heading
		means; it is off until it names a backend. Keys are the assistant's
		(=assistant.chatgpt=, =assistant.gemini=) unless given here.

		#+BEGIN_SRC yaml
		related:
		  engine: auto            # auto (embeddings when ready, else words), words or embeddings
		  embeddings:
		    backend: ollama       # ollama, local, openai or gemini
		    model: nomic-embed-text   # local: runtime:name or server:name (llamacpp:nomic-embed-text-v1.5)
		    url: ""               # another endpoint (ollama's, or an OpenAI-compatible /v1)
		    apiKey: ""            # as the assistant's: the key, env:NAME or keyring:NAME
		    perMinute: 60         # requests a minute at most (a request is a batch)
		    batch: 16             # headings per request
		    blend: 0.25           # how much of the words score is mixed into the embeddings one (0-1)
		#+END_SRC

		Vectors are kept in =<config>_related_vectors.gob= beside the
		server's yaml, by a hash of each heading's text, so only what changed
		is asked for again.
	EDOC */
	Related RelatedSettings `yaml:"related"`
	/* SDOC: Settings
	* Map View
		For =features: mapView:=: where addresses are looked up and where the
		map's pictures come from. Every key is optional. Coordinates found for
		an address are kept in =<config>_geocode.json= beside the yaml, so each
		address is asked for once; the lookups go one a second, as
		Nominatim's usage policy asks.

		#+BEGIN_SRC yaml
		mapView:
		  geocodeUrl: https://nominatim.openstreetmap.org/search   # any Nominatim-compatible search
		  email: ""            # sent with each lookup, as Nominatim asks of heavy users
		  autoGeocode: false   # true: look up new addresses as the map asks for them
		  geoProperty: GEO     # where "write the coordinates back" puts them
		  tileUrl: https://tile.openstreetmap.org/{z}/{x}/{y}.png
		  tileDarkUrl: ""      # tiles for dark pages; empty: the light tiles, darkened
		  attribution: "© OpenStreetMap contributors"
		  staticTiles: true    # false: exported maps are drawn without tiles (pins on a grid)
		#+END_SRC
	EDOC */
	MapView MapViewSettings `yaml:"mapView"`
	/* SDOC: Settings
	* Local images
		For =features: localImages:= (org-download): pictures linked from the web are downloaded beside the
		notes and the links pointed at the copies, with org-download's
		=#+DOWNLOADED: url @ time= line above each.

		#+BEGIN_SRC yaml
		localImages:
		  dir: images             # beside the org file; {file} for a folder per file (images/{file})
		  auto: false             # download on save
		  ignore: [example.com]   # hosts (and their subdomains) left alone
		  maxImageMB: 20          # a bigger picture is skipped
		  maxRunMB: 200           # one run stops downloading after this much
		  allowPrivate: false     # true: fetch from localhost and private addresses too
		  svg: false              # true: keep svg pictures as well (they can carry scripts)
		  annotate: true          # false: no #+DOWNLOADED: line
		#+END_SRC
	EDOC */
	LocalImages LocalImagesSettings `yaml:"localImages"`
	/* SDOC: Settings
	* CalDAV and CardDAV
		Your dated headings as a calendar and your contacts as an address book,
		for a phone's own Calendar and Contacts apps, read and write. Off unless
		enabled, and then reachable only with an app password made for it
		(=orgs dav password=), never your login password, and only over https
		(or from this machine) unless =allowHttp= says otherwise.

		#+BEGIN_SRC yaml
		dav:
		  enable: true
		  readOnly: false                # true: the phone can look, not change
		  calendar: true                 # the calendar (default true)
		  contacts: true                 # the address book (default true)
		  calendarQuery: ""              # which headings; default every dated, open, unarchived one
		  done: false                    # include finished headings' dates
		  contactQuery: ""               # which headings are contacts; default contact records
		                                 #   and any heading with an EMAIL or PHONE property
		  newEvents: inbox.org           # where an event made on the phone is filed
		  allowHttp: false               # plain http from other machines (behind a VPN, say)
		#+END_SRC

		Moving an event moves its heading's SCHEDULED, DEADLINE or timestamp
		(a line edit; the repeater is kept); renaming it renames the heading.
		Deleting an event takes the date off the heading and leaves the
		heading. Deleting a contact is refused.
	EDOC */
	Dav DavSettings `yaml:"dav"`
	/* SDOC: Settings
	* Hooks
		Run a program, a shell line or a webhook when something happens: a
		heading changes keyword, a clock stops, a capture lands, a deadline
		passes - or any other event on the =/events= stream. Off unless enabled.
		See *Hooks* for the fields each event carries.

		#+BEGIN_SRC yaml
		hooks:
		  enable: true
		  timeout: 30s                     # default for every rule
		  rules:
		    - name: done-log
		      on: [statechange]
		      match: {to: "DONE|CANCELLED"}  # case-insensitive regexps, whole value
		      run: ["/usr/local/bin/log-done", "{{headline}}", "{{file}}"]
		    - name: work-to-slack
		      on: [statechange, capture]
		      match: {tags: work}          # any tag
		      url: https://hooks.slack.com/services/...
		      secret: env:SLACK_HOOK_SECRET  # signs the body: X-Orgs-Signature
		    - name: overdue
		      on: [deadline]
		      shell: 'say "$ORGS_HEADLINE is overdue"'
		#+END_SRC
	EDOC */
	Hooks HookSettings `yaml:"hooks"`
	/* SDOC: Settings
	* Refresh
		What the server keeps current by itself: source blocks with
		=:schedule=, dynamic blocks with =:refresh=, files with =#+REFRESH:=
		(see *Keeping Blocks Current*).

		#+BEGIN_SRC yaml
		refresh:
		  every: 1h          # every file's dynamic blocks and #+TBLFM tables
		  onExport: true     # exports read them refreshed, in memory (default)
		  scheduled: true    # run :schedule blocks; needs babel.enable (default)
		  tick: 30           # seconds between looks at what is due
		#+END_SRC
	EDOC */
	Refresh RefreshSettings `yaml:"refresh"`
	/* SDOC: Settings
	* Publishing to GitHub Pages
		Places an exported page (a file through the html exporter, a gantt
		chart, a slide deck) can be published to: a folder on a branch of a
		GitHub repository that GitHub Pages serves. Publish with
		=orgs export -f html notes.org -publish site=, =orgs publish page.html -to site=,
		or the Publish buttons in worg's file view and gantt chart.

		#+BEGIN_SRC yaml
		publish:
		  - name: site
		    repo: ihdavids/notes        # owner/repo
		    branch: gh-pages            # the branch Pages serves (default: the repo's default branch)
		    dir: plans                  # a folder within it (default: its root)
		    url: https://notes.example.com   # where the branch is served, for a custom domain
		#+END_SRC

		| key      | default                    | meaning |
		|----------+----------------------------+---------|
		| repo     | (required)                 | owner/repo |
		| branch   | the repo's default branch  | the branch the file is committed to |
		| dir      | the branch's root          | the folder the file goes into |
		| url      | https://owner.github.io/repo/ | where Pages serves the branch's root (or its /docs, if that is what Pages is pointed at) |
		| api      | https://api.github.com     | an Enterprise server's api, https://ghe.example.com/api/v3 |
		| keyring  | orgs-github                | the keyring entry holding the token |
		| tokenEnv | GITHUB_TOKEN, then GH_TOKEN | the environment variable tried when the keyring has nothing |
		| message  | orgs: publish {path}       | the commit message |

		The token is the one the GitHub poller uses: =orgs forge token github=
		puts it in the keyring. It needs Contents read and write on the
		repository (a fine-grained token), or the =repo= scope (a classic one).
		Each publish is one commit of one file through the contents api, so no
		git checkout is needed; publishing a page that has not changed makes no
		commit. Pictures the page shows from the org folders (=/images/=,
		=/orgimages/=, =/orgfonts/=) are put into the page as data, so it works
		on its own away from this server.
	EDOC */
	Publish []PublishTarget `yaml:"publish"`
	/* SDOC: Settings
	* The phone app
		=/m/= is a small app for a phone, installed from the browser (see the
		Mobile guide). Everything here is optional.

		#+BEGIN_SRC yaml
		mobile:
		  url: https://192.168.1.20:8443     # where the phone reaches this server (over your VPN, or tailscale); orgs pair puts it in the QR code
		  capture: Todo                      # the capture template quick add files with (default: the first entry template)
		  inbox: 'IsTask() && InFile("inbox.org")'   # what the Inbox tab lists (default: open tasks in the capture's file)
		  pairMinutes: 10                    # how long a pairing code works
		  push: true                         # false: never send Web Push, even to a subscribed phone
		  contact: mailto:me@example.com     # given to the push service with every message (RFC 8292)
		#+END_SRC

		| key         | default                      | meaning |
		|-------------+------------------------------+---------|
		| url         | the -url the pairing client uses | the address printed in the pairing QR code |
		| capture     | the first =entry= template   | the template quick add, voice notes and shares file with |
		| inbox       | open tasks in that template's file | the query the Inbox tab shows |
		| pairMinutes | 10                           | the life of a code from =orgs pair= |
		| push        | true                         | send notifications to subscribed phones |
		| contact     | mailto:orgs@localhost        | the VAPID subject |
	EDOC */
	Mobile MobileSettings `yaml:"mobile"`
	/* SDOC: Settings
	* The Agenda

		=GET /agenda= works out what lands on each day (repeaters, ranges,
		overdue items carried to today, deadline warnings). A deadline starts
		showing on today this many days before it is due, unless its stamp
		names its own warning period (=<2026-10-20 Tue -3d>=):

		#+BEGIN_SRC yaml
		agenda:
		  deadlineWarningDays: 14
		#+END_SRC

		Unset is org's own 14. =0= shows a deadline only on its day (and as
		overdue after it).

		=agenda.groups= sorts every agenda into titled groups, as
		org-super-agenda does, while =features.superAgenda= is on (see
		/Grouped agendas/ in the optional org packages).
	EDOC */
	Agenda AgendaSettings `yaml:"agenda"`
	/* SDOC: Settings
	* Inbox Triage and the Weekly Review

		What =orgs triage=, =orgs review week= and worg's Inbox and Weekly
		Review tabs treat as the inbox, as someday, and as waiting:

		#+BEGIN_SRC yaml
		review:
		  inbox: 'InFile("(^|/)inbox[.]org$") && !IsArchived() && !IsDone()'
		  somedayKeywords: [SOMEDAY, MAYBE]
		  somedayTags: [someday, maybe]
		  waiting: 'IsStatus("WAITING") && !IsArchived()'
		  waitingDays: 7
		#+END_SRC

		Every key may be left out; the values above are the defaults. Only the
		outermost heading a query finds is an item - the headings under it go
		wherever it goes.
	EDOC */
	Review ReviewSettings `yaml:"review"`
	/* SDOC: Settings
	* Timesheets and Invoices

		Who =orgs invoice= and =orgs timesheet= bill, and how. Time belongs to
		a client by a =:CLIENT:= property (inherited, or a file's
		=#+PROPERTY: CLIENT acme=), else by a tag naming one of the clients
		below; =RATE= and =BILLABLE: no= are read the same way.

		#+BEGIN_SRC yaml
		invoice:
		  from:
		    name: "Lantern Bay Consulting"
		    address: ["400 Main St", "Anytown ON A1A 1A1"]
		    email: billing@example.com
		    taxId: "GST 123456789"
		  currency: CAD
		  rate: 120            # an hour, when nothing else says
		  round: 15            # bill each line in quarter hours
		  roundMode: up        # up, nearest or down
		  taxRate: 15
		  taxName: HST
		  termDays: 30
		  number: "{CLIENT}-{yyyy}{mm}"
		  payment: ["Transit 00123  Account 4567890", "e-Transfer: billing@example.com"]
		  theme: classic       # classic, modern, minimal, ledger, studio, letterpress
		  accent: "#7a2e3a"
		  paper: letter        # or a4
		  logo: ~/brand/logo.png
		  clients:
		    acme:
		      name: "Acme Corporation"
		      contact: "Accounts Payable"
		      address: ["1 Road Runner Way", "Phoenix AZ"]
		      rate: 150
		      currency: USD
		      taxRate: 0
		      aliases: [acmeco]
		#+END_SRC

		Every key may be left out.
	EDOC */
	Invoice InvoiceSettings `yaml:"invoice"`
	/* SDOC: Settings
	* Finances: Investments, Tax And Prices

		How the lots, gains and investment income reports work out tax, and
		where prices may be fetched from. Every key may be left out; a
		report's own words (=method=, =yearstart=…) win over these.

		#+BEGIN_SRC yaml
		ledger:
		  lots:
		    method: fifo          # fifo, lifo, hifo, average (Canada's ACB), specific
		    methodFor:            # per account (a regular expression)
		      "Assets:TFSA": average
		    pool: true            # average cost pooled across accounts (the CRA's rule)
		    longTermDays: 365     # 0: no short/long split
		    yearStart: "01-01"    # the UK's is "04-06"
		    washDays: 30          # -1: no wash-sale flags
		  currencies: [CAD, USD]  # the currencies report, at once
		  prices:
		    file: prices.ledger   # where fetched prices are written (the main journal's folder)
		    quote: CAD            # what prices are in (the journal's main commodity)
		    sources:              # nothing is fetched unless a source is named
		      - name: ecb                       # exchange rates, no key
		      - name: yahoo
		      - name: alphavantage
		        apiKey: keyring:alphavantage    # or env:AV_KEY
		      - name: coingecko
		    symbols:              # commodity → where its price comes from
		      VTI: yahoo:VTI
		      XEQT: yahoo:XEQT.TO
		      EUR: ecb:EUR
		      BTC: coingecko:bitcoin
		#+END_SRC

		A commodity can name its own source in the journal instead:
		=commodity VTI= with =; price: yahoo:VTI= under it (beancount:
		=price: "USD:yahoo/VTI"= metadata). A fetch sends the source only
		the symbol and the days asked for: no account, amount or holding.
	EDOC */
	Ledger LedgerSettings `yaml:"ledger"`
	/* SDOC: Settings
	* Default Author
		Default author parameter to use when generating new templates
		#+BEGIN_SRC yaml
		 author: "John Smith"
		#+END_SRC
		EDOC */
}

func (self *ServerSettings) GetTokenExpiry() time.Duration {
	if strings.TrimSpace(self.TokenExpiry) == "" {
		return 1 * time.Hour
	}
	if d, err := ParseLongDuration(self.TokenExpiry); err == nil && d > 0 {
		return d
	}
	log.Default().Printf("WARNING: Invalid tokenExpiry %q, using default 1h\n", self.TokenExpiry)
	return 1 * time.Hour
}

// GetRefreshExpiry is how long after its last renewal a token may still be
// renewed (refreshExpiry), 0 for not at all once it has run out.
func (self *ServerSettings) GetRefreshExpiry() time.Duration {
	v := strings.TrimSpace(self.RefreshExpiry)
	switch v {
	case "":
		return 30 * 24 * time.Hour
	case "0", "off", "no", "false":
		return 0
	}
	if d, err := ParseLongDuration(v); err == nil && d >= 0 {
		return d
	}
	log.Default().Printf("WARNING: Invalid refreshExpiry %q, using default 30d\n", self.RefreshExpiry)
	return 30 * 24 * time.Hour
}

var longDurationRe = regexp.MustCompile(`(\d+(?:\.\d+)?)([dw])`)

// ParseLongDuration is time.ParseDuration that also takes d (days) and w
// (weeks), which a login lifetime is usually counted in: "7d", "2w", "1d12h".
func ParseLongDuration(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	var extra time.Duration
	rest := longDurationRe.ReplaceAllStringFunc(s, func(m string) string {
		p := longDurationRe.FindStringSubmatch(m)
		n, _ := strconv.ParseFloat(p[1], 64)
		unit := 24 * time.Hour
		if p[2] == "w" {
			unit *= 7
		}
		extra += time.Duration(n * float64(unit))
		return ""
	})
	if rest == "" {
		if extra == 0 {
			return 0, fmt.Errorf("not a duration: %q", s)
		}
		return extra, nil
	}
	d, err := time.ParseDuration(rest)
	if err != nil {
		return 0, err
	}
	return d + extra, nil
}

func (self *ServerSettings) Validate() {
	// You HAVE to have a orgdir
	if len(self.OrgDirs) < 1 {
		log.Default().Fatalln("Config file must specify orgDirs parameter!", self.OrgDirs)
	}
	// You have to have a salt of some kind defined
	if self.OrgSalt == KBAD_SALT {
		fmt.Fprintf(os.Stderr, "B")
		log.Default().Printf("BAD SALT!\n>> You NEED to set orgSalt in your config file!\n")
	}
}

const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789!@#$%^&*()"

func generateRandomString(length int) string {
	seededRand := mrand.New(mrand.NewSource(time.Now().UnixNano())) // Seed the random number generator
	b := make([]byte, length)
	for i := range b {
		b[i] = charset[seededRand.Intn(len(charset))]
	}
	return string(b)
}

func (self *ServerSettings) RandomKeyVal() string {
	//tHash := sha1.New()
	//tHash.Write([]byte(generateRandomString(32)))
	// tHash.Sum(nil)	// 32 bytes = 256 bits, recommended for HS256
	key := make([]byte, 32)
	_, err := rand.Read(key)
	if err != nil {
		log.Fatal(err)
	}
	return b64.StdEncoding.EncodeToString(key)
}

func (self *ServerSettings) Init() {
	// Really you should not use these and should provide your own!
	// But at least these are cryptographically sound as a time based
	// randomly generated string that we sha1 hash and base 64 encode
	// to produce something that should work as our keyset
	//privateKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	self.OrgJWS = self.RandomKeyVal()
	self.OrgJWE = self.RandomKeyVal()
	// The default keystore is useless, we need to force the user to make one of their own
	self.Keystore = ""
	self.OrgSalt = KBAD_SALT
	self.TokenExpiry = "1h"
	self.ServePath = "/org"
	self.Port = 8010
	self.TLSPort = 443
	self.ServerCrt = "server.crt"
	self.ServerKey = "server.key"
	self.AllowHttp = false
	self.AllowHttps = true
	self.TemplatePath = "./templates"
	self.DayPageTemplate = "daypage.tpl"
	self.DndSessionTemplate = "dndsession.tpl"
	self.DndSessionPath = "dndsessions"
	self.DayPagePath = "./daypages"
	self.DayPageMode = "week"
	self.DayPageModeWeekDay = "Monday"
	self.GoLinksFile = "links.org"
	self.GoLinksHeading = "Links"
	self.ChecklistsFile = "inbox.org"
	self.ChecklistsHeading = "Checklists"
	self.DayPageMaxSearchBack = 30 // How many weeks back should we look to pull last weeks tasks from.
	self.UseTagForProjects = true
	self.CaptureTemplates = []CaptureTemplate{}
	self.AccessControl = "null"
	self.RefileTargets = []string{".*\\.org"}
	gpu := true
	self.Babel = BabelSettings{
		// Off. Turning it on is a decision somebody has to make on purpose.
		Enable:    false,
		Languages: []string{},
		Timeout:   30,
		Commands:  map[string][]string{},
	}
	self.LanguageTool = LanguageToolSettings{
		Port:   8082,
		Docker: "erikvl87/languagetool",
		Java:   "java",
	}
	self.Voice = VoiceSettings{
		Models:   "",
		Port:     8081,
		Gpu:      &gpu,
		Url:      "",
		Model:    "",
		Language: "",
		Dir:      "audio",
		Timeout:  600,
		MaxMb:    64,
		Tags:     []string{"voice"},
	}
}

// The agenda's settings (GET /agenda, agenda.go).
type AgendaSettings struct {
	// Days before a deadline it warns on today, when its stamp names no -Nd.
	// nil is org's default, 14.
	DeadlineWarningDays *int `yaml:"deadlineWarningDays"`
	// Custom agenda views every user sees (org-agenda-custom-commands),
	// beside org's built-in ones and each person's own.
	Views []AgendaView `yaml:"views"`
	// The order diary-* sexp dates take their arguments in, as Emacs's
	// calendar-date-style: american (month day year, the default), european
	// or iso.
	DateStyle string `yaml:"dateStyle"`
	// org-super-agenda-groups: what every agenda is grouped by while
	// features.superAgenda is on, unless a view section or request names
	// its own (superagenda.go).
	Groups []AgendaGroup `yaml:"groups"`
}

// What orgs may do about running a source block.
//
// Off unless it is turned on. Reading somebody's org files and executing the
// programs inside them are different promises, and the second one has to be
// made deliberately - the server may be reachable from anything on the
// network, and noAuth is a setting people use.
type BabelSettings struct {
	Enable bool `yaml:"enable"`
	// The languages that may be run. Empty means every one orgs knows how to
	// run; a list means only those, by the name written after #+BEGIN_SRC.
	Languages []string `yaml:"languages"`
	// Seconds one block may take before it is killed.
	Timeout int `yaml:"timeout"`
	// How to run a language, replacing what orgs would have used. The code is
	// handed to the command on standard input.
	Commands map[string][]string `yaml:"commands"`
	// Header arguments every block starts from, under the file's and the
	// headings' (org-babel-default-header-args): ":exports both :results output".
	DefaultHeaderArgs string `yaml:"defaultHeaderArgs"`
	// The same for one language, after DefaultHeaderArgs
	// (org-babel-default-header-args:python): python: ":session main".
	LanguageHeaderArgs map[string]string `yaml:"languageHeaderArgs"`
}

// CitationSettings is the `citations:` block: org's
// org-cite-global-bibliography and org-cite-export-processors.
type CitationSettings struct {
	// .bib (BibTeX/BibLaTeX) or .json (CSL-JSON) files every file may cite
	// from, besides its own #+bibliography: lines.
	Bibliography []string `yaml:"bibliography"`
	// What #+cite_export: says when a file says nothing: "basic", "basic
	// author-year numeric", "biblatex authoryear", "natbib plainnat".
	Export string `yaml:"export"`
}

// HookSettings is the `hooks:` block (hooks.go).
type HookSettings struct {
	Enable  bool       `yaml:"enable"`
	Timeout string     `yaml:"timeout"`
	Rules   []HookRule `yaml:"rules"`
}

// HookRule is one hook: which events, which of them, and what to do.
type HookRule struct {
	Name  string            `yaml:"name"`
	On    []string          `yaml:"on"`
	Match map[string]string `yaml:"match"`
	// A program and its arguments; {{field}} is replaced inside each argument.
	Run []string `yaml:"run"`
	// A line for sh -c; the event reaches it only as ORGS_* variables.
	Shell string `yaml:"shell"`
	Dir   string `yaml:"dir"`
	// A webhook: the event is POSTed as json.
	Url     string            `yaml:"url"`
	Headers map[string]string `yaml:"headers"`
	// Signs the body (HMAC-SHA256, X-Orgs-Signature). env:NAME and keyring:NAME
	// read it from there.
	Secret  string `yaml:"secret"`
	Timeout string `yaml:"timeout"`
	// Runs a minute at most; past it the event is skipped and said (default
	// 30). What stops a hook that edits a file from setting itself off for
	// ever.
	Limit int `yaml:"limit"`
}

// DavSettings is the `dav:` block (dav.go).
type DavSettings struct {
	Enable        bool   `yaml:"enable"`
	ReadOnly      bool   `yaml:"readOnly"`
	Calendar      *bool  `yaml:"calendar"`
	Contacts      *bool  `yaml:"contacts"`
	CalendarQuery string `yaml:"calendarQuery"`
	Done          bool   `yaml:"done"`
	ContactQuery  string `yaml:"contactQuery"`
	NewEvents     string `yaml:"newEvents"`
	AllowHttp     bool   `yaml:"allowHttp"`
}

func (d DavSettings) CalendarOn() bool { return d.Enable && (d.Calendar == nil || *d.Calendar) }
func (d DavSettings) ContactsOn() bool { return d.Enable && (d.Contacts == nil || *d.Contacts) }

// TransclusionSettings is the `transclusion:` block (transclude.go).
type TransclusionSettings struct {
	Enable bool `yaml:"enable"`
	Depth  int  `yaml:"depth"`
}

// FeatureSettings is the `features:` block (features.go): optional org
// packages, every one off unless turned on.
type FeatureSettings struct {
	ChecklistReset bool `yaml:"checklistReset"`
	Edna           bool `yaml:"edna"`
	Noter          bool `yaml:"noter"`
	Remark         bool `yaml:"remark"`
	Expiry         bool `yaml:"expiry"`
	AutoArchive    bool `yaml:"autoArchive"`
	Recur          bool `yaml:"recur"`
	ClockBudget    bool `yaml:"clockBudget"`
	Toc            bool `yaml:"toc"`
	Review         bool `yaml:"review"`
	Chef           bool `yaml:"chef"`
	Ledger         bool `yaml:"ledger"`
	Canvas         bool `yaml:"canvas"`
	Tracker        bool `yaml:"tracker"`
	Related        bool `yaml:"related"`
	Excalidraw     bool `yaml:"excalidraw"`
	MediaNotes     bool `yaml:"mediaNotes"`
	Callouts       bool `yaml:"callouts"`
	BacklinkCounts bool `yaml:"backlinkCounts"`
	MapView        bool `yaml:"mapView"`
	Timeline       bool `yaml:"timeline"`
	MediaDb        bool `yaml:"mediaDb"`
	HoverEditor    bool `yaml:"hoverEditor"`
	AutoLinkTitle  bool `yaml:"autoLinkTitle"`
	LatexSuite     bool `yaml:"latexSuite"`
	LocalImages    bool `yaml:"localImages"`
	SuperAgenda    bool `yaml:"superAgenda"`
	OrgQl          bool `yaml:"orgQl"`
	StickyHeader   bool `yaml:"stickyHeader"`
}

// LinkTitleSettings is the `autoLinkTitle:` block (linktitle.go).
type LinkTitleSettings struct {
	Rules          []LinkTitleRule   `yaml:"rules"`
	Ignore         []string          `yaml:"ignore"`
	AllowPrivate   bool              `yaml:"allowPrivate"`
	KeepSiteName   bool              `yaml:"keepSiteName"`
	NoDefaultRules bool              `yaml:"noDefaultRules"`
	NoOembed       bool              `yaml:"noOembed"`
	Oembed         []LinkTitleOembed `yaml:"oembed"`
	CacheFor       string            `yaml:"cacheFor"`
	Timeout        string            `yaml:"timeout"`
	UserAgent      string            `yaml:"userAgent"`
}

// LinkTitleRule cleans the titles of one site: each Strip is a regular
// expression removed from the title.
type LinkTitleRule struct {
	Host  string   `yaml:"host" json:"Host"`
	Strip []string `yaml:"strip" json:"Strip"`
}

// LinkTitleOembed is an oEmbed endpoint for a host: the page's url is
// appended to Url, query-escaped.
type LinkTitleOembed struct {
	Host string `yaml:"host" json:"Host"`
	Url  string `yaml:"url" json:"Url"`
}

// LatexSuiteSettings is the `latexSuite:` block (internal/app/orgs/latexsuite.go).
type LatexSuiteSettings struct {
	Snippets  string `yaml:"snippets"`
	NoBuiltin bool   `yaml:"noBuiltin"`
	Katex     string `yaml:"katex"`
}

// ExpirySettings is the `expiry:` block (expiry.go).
type ExpirySettings struct {
	Handler string `yaml:"handler"`
	Keyword string `yaml:"keyword"`
	Wait    string `yaml:"wait"`
	Every   string `yaml:"every"`
}

// AutoArchiveSettings is the `autoArchive:` block (expiry.go).
type AutoArchiveSettings struct {
	After string `yaml:"after"`
	Mode  string `yaml:"mode"`
	Query string `yaml:"query"`
}

// BacklinkCountsSettings is the `backlinkCounts:` block (backlinkcounts.go).
type BacklinkCountsSettings struct {
	Export   bool `yaml:"export"`
	Mentions bool `yaml:"mentions"`
}

// ClockBudgetSettings is the `clockBudget:` block (clockbudget.go).
type ClockBudgetSettings struct {
	DailyHours float64 `yaml:"dailyHours"`
	Notify     *bool   `yaml:"notify"`
}

// MobileSettings is the `mobile:` block (internal/app/orgs/mobile.go).
type MobileSettings struct {
	Url         string `yaml:"url"`
	Capture     string `yaml:"capture"`
	Inbox       string `yaml:"inbox"`
	PairMinutes int    `yaml:"pairMinutes"`
	Push        *bool  `yaml:"push"`
	Contact     string `yaml:"contact"`
}

// RelatedSettings is the `related:` block (internal/app/orgs/related.go).
// MapViewSettings is the `mapView:` block (mapview.go).
type MapViewSettings struct {
	GeocodeUrl  string `yaml:"geocodeUrl"`
	Email       string `yaml:"email"`
	AutoGeocode bool   `yaml:"autoGeocode"`
	GeoProperty string `yaml:"geoProperty"`
	TileUrl     string `yaml:"tileUrl"`
	TileDarkUrl string `yaml:"tileDarkUrl"`
	Attribution string `yaml:"attribution"`
	StaticTiles *bool  `yaml:"staticTiles"`
}

type RelatedSettings struct {
	Engine     string                    `yaml:"engine"`
	Embeddings RelatedEmbeddingsSettings `yaml:"embeddings"`
}

// RelatedEmbeddingsSettings is `related.embeddings:`: the model that turns a
// heading's text into a vector.
type RelatedEmbeddingsSettings struct {
	Backend   string  `yaml:"backend"`
	Model     string  `yaml:"model"`
	Url       string  `yaml:"url"`
	ApiKey    string  `yaml:"apiKey"`
	PerMinute int     `yaml:"perMinute"`
	Batch     int     `yaml:"batch"`
	Blend     *float64 `yaml:"blend"`
}

// LocalImagesSettings is the `localImages:` block (localimages.go).
type LocalImagesSettings struct {
	Dir          string   `yaml:"dir"`
	Auto         bool     `yaml:"auto"`
	Ignore       []string `yaml:"ignore"`
	MaxImageMB   int      `yaml:"maxImageMB"`
	MaxRunMB     int      `yaml:"maxRunMB"`
	AllowPrivate bool     `yaml:"allowPrivate"`
	Svg          bool     `yaml:"svg"`
	Annotate     *bool    `yaml:"annotate"`
}

// RecurSettings is the `recur:` block (recur.go).
type RecurSettings struct {
	Weekdays string `yaml:"weekdays"`
}

// RemarkSettings is the `remark:` block (remark.go).
type RemarkSettings struct {
	NotesFile string `yaml:"notesFile"`
}

// HoverEditorSettings is the `hoverEditor:` block (preview.go).
type HoverEditorSettings struct {
	NoWeb        bool   `yaml:"noWeb"`
	PrivateHosts bool   `yaml:"privateHosts"`
	Timeout      string `yaml:"timeout"`
	UserAgent    string `yaml:"userAgent"`
}

// MediaDbSettings is the `mediaDb:` block (mediadb.go).
type MediaDbSettings struct {
	Contact  string                  `yaml:"contact"`
	Language string                  `yaml:"language"`
	NoCovers bool                    `yaml:"noCovers"`
	NoTags   bool                    `yaml:"noTags"`
	MaxTags  int                     `yaml:"maxTags"`
	Keys     map[string]string       `yaml:"keys"`
	Urls     map[string]string       `yaml:"urls"`
	Kinds    map[string]MediaDbKind  `yaml:"kinds"`
}

// MediaDbKind is where one kind of thing goes and what it writes.
type MediaDbKind struct {
	File    string   `yaml:"file"`
	Under   string   `yaml:"under"`
	Capture string   `yaml:"capture"`
	Sources []string `yaml:"sources"`
	Fields  []string `yaml:"fields"`
	Status  string   `yaml:"status"`
}

// ChefSettings is the `chef:` block (chef.go).
type ChefSettings struct {
	File       string `yaml:"file"`
	Checkboxes bool   `yaml:"checkboxes"`
	NoRecord   bool   `yaml:"noRecord"`
	NoPictures bool   `yaml:"noPictures"`
}

// RefreshSettings is the `refresh:` block (refresh.go).
//
//	refresh:
//	  every: 1h          # every file's dynamic blocks and #+TBLFM tables, this often
//	  onExport: true     # an export sees them refreshed (in memory; the file is not written)
//	  scheduled: true    # run :schedule source blocks (needs babel.enable)
//	  tick: 30           # seconds between looks at what is due
type RefreshSettings struct {
	Every string `yaml:"every"`
	// A pointer so that unset can mean "on".
	OnExport  *bool `yaml:"onExport"`
	Scheduled *bool `yaml:"scheduled"`
	Tick      int   `yaml:"tick"`
}

// ExportRefresh says whether an export should see refreshed blocks.
func (r RefreshSettings) ExportRefresh() bool { return r.OnExport == nil || *r.OnExport }

// RunScheduled says whether :schedule blocks are run.
func (r RefreshSettings) RunScheduled() bool { return r.Scheduled == nil || *r.Scheduled }

// LedgerSettings is the finance mode's own settings (features.ledger).
type LedgerSettings struct {
	Lots       LedgerLotSettings   `yaml:"lots" json:"lots"`
	Currencies []string            `yaml:"currencies" json:"currencies"`
	Prices     LedgerPriceSettings `yaml:"prices" json:"prices"`
}

type LedgerLotSettings struct {
	Method       string            `yaml:"method" json:"method"`
	MethodFor    map[string]string `yaml:"methodFor" json:"methodFor"`
	Pool         bool              `yaml:"pool" json:"pool"`
	LongTermDays *int              `yaml:"longTermDays" json:"longTermDays"`
	YearStart    string            `yaml:"yearStart" json:"yearStart"`
	WashDays     int               `yaml:"washDays" json:"washDays"`
}

type LedgerPriceSettings struct {
	File    string              `yaml:"file" json:"file"`
	Quote   string              `yaml:"quote" json:"quote"`
	Sources []LedgerPriceSource `yaml:"sources" json:"sources"`
	Symbols map[string]string   `yaml:"symbols" json:"symbols"`
}

type LedgerPriceSource struct {
	Name    string `yaml:"name" json:"name"`
	BaseUrl string `yaml:"baseUrl" json:"baseUrl"`
	// A literal, env:NAME or keyring:NAME. Never answered to a client.
	ApiKey string `yaml:"apiKey" json:"-"`
}

// PathList is a setting naming one folder or several: a yaml string or a
// list of strings. Empty entries are dropped.
type PathList []string

func (l *PathList) UnmarshalYAML(unmarshal func(interface{}) error) error {
	var one string
	if err := unmarshal(&one); err == nil {
		*l = nil
		if strings.TrimSpace(one) != "" {
			*l = PathList{strings.TrimSpace(one)}
		}
		return nil
	}
	var many []string
	if err := unmarshal(&many); err != nil {
		return err
	}
	*l = nil
	for _, p := range many {
		if p = strings.TrimSpace(p); p != "" {
			*l = append(*l, p)
		}
	}
	return nil
}
