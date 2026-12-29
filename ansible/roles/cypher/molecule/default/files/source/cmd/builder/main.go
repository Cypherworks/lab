// A stand-in that runs each playbook on each host once, with the real Ansible
// and the options for ssh that Builder uses, and then waits.
package main

import (
	"encoding/json"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"cypher/standin"
)

type settings struct {
	Ansible struct {
		Folder     string
		KeyFile    string `json:"key_file"`
		KnownHosts string `json:"known_hosts_file"`
	}
	Playbooks map[string]struct{ File string }
	Hosts     map[string]struct{ Address, User string }
}

func main() {
	content, err := os.ReadFile(os.Args[2])
	if err != nil {
		log.Fatal(err)
	}
	var s settings
	if err := json.Unmarshal(content, &s); err != nil {
		log.Fatal("the settings aren't JSON")
	}
	home, err := os.MkdirTemp("", "builder-")
	if err != nil {
		log.Fatal(err)
	}
	for name, book := range s.Playbooks {
		for host, at := range s.Hosts {
			run := exec.Command("ansible-playbook", "--inventory", at.Address+",", "--user", at.User, filepath.Join(s.Ansible.Folder, book.File))
			run.Dir = home
			run.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "LANG=C.UTF-8", "ANSIBLE_LOCAL_TEMP=" + home,
				"ANSIBLE_PRIVATE_KEY_FILE=" + s.Ansible.KeyFile, "ANSIBLE_SSH_TRANSFER_METHOD=piped",
				"ANSIBLE_SSH_ARGS=-F none -o UserKnownHostsFile=" + s.Ansible.KnownHosts + " -o StrictHostKeyChecking=yes -o ControlMaster=no"}
			out, err := run.CombinedOutput()
			log.Printf("stand-in ran %s on %s: %v", name, host, err)
			if err != nil {
				log.Print(strings.ReplaceAll(string(out), "\n", " | "))
			}
		}
	}
	standin.Run()
}
