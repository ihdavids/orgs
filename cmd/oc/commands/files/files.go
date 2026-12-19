package files

// orgs files - every org file the server reads.
//
//	orgs files               pick files (fzf) and open them in the editor
//	orgs files -dirs         list the org directories, with how many files each
//	orgs files -dir work     only the files in that org directory
//
// With several org directories a file is shown as its directory's name and
// the path under it (`work/projects/plan.org`), as worg's file tree shows it.
// -json is the files' full paths (or the directories, with -dirs).
//
// Selecting a file opens it in your chosen editor.

/*
import (
	"flag"
	"fmt"
	"log"

	"github.com/ihdavids/orgs/cmd/oc/commands"
	"github.com/ihdavids/orgs/internal/common"

	"github.com/koki-develop/go-fzf"
)

type FilesQuery struct {
}

func (self *FilesQuery) Unmarshal(unmarshal func(interface{}) error) error {
	return unmarshal(self)
}

func (self *FilesQuery) SetupParameters(*flag.FlagSet) {
}

func (self *FilesQuery) Exec(core *commands.Core) {
	var qry map[string]string = map[string]string{}
	var reply common.FileList = common.FileList{}

	commands.SendReceiveGet(core, "files", qry, &reply)
	if commands.Render([]string(reply), nil) {
		return
	}
	if reply != nil {
		f, err := fzf.New(
			fzf.WithNoLimit(true),
			fzf.WithCountViewEnabled(true),
			fzf.WithCountView(func(meta fzf.CountViewMeta) string {
				return fmt.Sprintf("items: %d, selected: %d", meta.ItemsCount, meta.SelectedCount)
			}),
		)
		if err != nil {
			log.Fatal(err)
		}
		idxs, err := f.Find(reply, func(i int) string { return reply[i] })
		if err != nil {
			log.Fatal(err)
		}

		for _, i := range idxs {
			core.LaunchEditor(reply[i], 0)
			//fmt.Println(reply[i])
		}
	} else {
		fmt.Printf("Err")
	}
}

// init function is called at boot
func init() {
	commands.AddCmd("files", "query information about files in DB",
		func() commands.Cmd {
			return &FilesQuery{}
		})
}
*/

/*
func ShowFileList(c *rpc.Client) {
	var reply common.FileList
	err := c.Call("Db.GetFileList", nil, &reply)
	if err != nil {
		log.Printf("%v", err)
	} else {
		log.Printf("%v", reply)
	}
}
*/

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/ihdavids/orgs/cmd/oc/commands"
	"github.com/ihdavids/orgs/internal/common"
	fzf "github.com/junegunn/fzf/src"
)

type FilesQuery struct {
	Dirs bool
	Dir  string
}

func (self *FilesQuery) Unmarshal(unmarshal func(interface{}) error) error {
	return unmarshal(self)
}

func (self *FilesQuery) StartPlugin(manager *common.PluginManager) {
}

func (self *FilesQuery) SetupParameters(fs *flag.FlagSet) {
	fs.BoolVar(&self.Dirs, "dirs", false, "list the org directories instead of the files")
	fs.StringVar(&self.Dir, "dir", "", "only files in this org directory (its name, number or path)")
}

// pickDir finds the org directory a -dir word names: its name, number or
// path, or one folder of its name (`work` for `work/notes`) when only one
// directory has that folder.
func pickDir(dirs []common.OrgDir, word string) (common.OrgDir, bool) {
	w := strings.Trim(word, "/")
	for _, d := range dirs {
		if w == d.Name || w == fmt.Sprint(d.Index) || word == d.Path ||
			(strings.Contains(w, "/") && strings.HasSuffix(d.Path, "/"+w)) {
			return d, true
		}
	}
	var hit []common.OrgDir
	for _, d := range dirs {
		for _, part := range strings.Split(d.Name, "/") {
			if part == w {
				hit = append(hit, d)
				break
			}
		}
	}
	if len(hit) == 1 {
		return hit[0], true
	}
	return common.OrgDir{}, false
}

func (self *FilesQuery) Exec(core *commands.Core) {
	var qry map[string]string = map[string]string{}
	var reply common.FileList = common.FileList{}
	dirs := commands.OrgDirs(core)

	if self.Dirs {
		commands.Render(dirs, func() {
			for _, d := range dirs {
				fmt.Printf("%d  %-20s %5d files  %s\n", d.Index, d.Name, d.Files, d.Path)
			}
		})
		return
	}

	commands.SendReceiveGet(core, "files", qry, &reply)
	if self.Dir != "" {
		d, ok := pickDir(dirs, self.Dir)
		if !ok {
			names := []string{}
			for _, d := range dirs {
				names = append(names, d.Name)
			}
			commands.Fail("no one org directory called %s (there are: %s)", self.Dir, strings.Join(names, ", "))
			os.Exit(1)
		}
		kept := common.FileList{}
		for _, f := range reply {
			if common.OrgDirIndex(commands.OrgDirPaths(dirs), f) == d.Index {
				kept = append(kept, f)
			}
		}
		reply = kept
	}
	// A chooser is no use to a program, so -json and -format answer with the
	// list instead of opening one.
	if commands.Render([]string(reply), nil) {
		return
	}
	if !commands.Interactive() {
		for _, f := range reply {
			fmt.Println(f)
		}
		return
	}
	if reply != nil {

		// Tab separated: the full path for the preview and the answer, then
		// the label that is shown and searched (rule 3 of the pickers).
		inputChan := make(chan string)
		go func() {
			for _, s := range reply {
				inputChan <- s + "\t" + commands.FileLabel(dirs, s)
			}
			close(inputChan)
		}()

		output := []string{}
		outputChan := make(chan string)
		go func() {
			for s := range outputChan {
				output = append(output, s)
			}
		}()

		args := []string{"--multi", "--reverse", "--border", "--height=40%",
			"--delimiter", "\t", "--with-nth", "2",
			"--preview", "bat --style=numbers --color=always --line-range :500 {1}"}
		if len(dirs) > 1 {
			names := []string{}
			for _, d := range dirs {
				names = append(names, fmt.Sprintf("%s (%d)", d.Name, d.Files))
			}
			args = append(args, "--header", "org directories: "+strings.Join(names, " · "))
		}
		options, _ := fzf.ParseOptions(true, args)

		// Set up input and output channels
		options.Input = inputChan
		options.Output = outputChan

		// Run fzf
		fzf.Run(options)

		for _, o := range output {
			if i := strings.Index(o, "\t"); i >= 0 {
				o = o[:i]
			}
			core.LaunchEditor(o, 0)
		}
	} else {
		fmt.Printf("Err")
	}
}

// init function is called at boot
func init() {
	commands.AddCmd("files", "query information about files in DB",
		func() commands.Cmd {
			return &FilesQuery{}
		})
}
