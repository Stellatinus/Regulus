package nodeaccess

import (
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// DetectAgentDataDir finds the data directory of the agent on this machine:
// data_dir of /etc/regulus/agent.yaml when it is an absolute path, else
// /var/lib/regulus-agent when it exists (a server that runs only the agent),
// else /var/lib/regulus (the hub's own server, whose built-in agent uses the
// hub's data directory).
func DetectAgentDataDir(h Host) string {
	if data, err := os.ReadFile(p(h, "/etc/regulus/agent.yaml")); err == nil {
		var c struct {
			DataDir string `yaml:"data_dir"`
		}
		if yaml.Unmarshal(data, &c) == nil && filepath.IsAbs(c.DataDir) {
			return c.DataDir
		}
	}
	if st, err := os.Stat(p(h, "/var/lib/regulus-agent")); err == nil && st.IsDir() {
		return "/var/lib/regulus-agent"
	}
	return "/var/lib/regulus"
}
