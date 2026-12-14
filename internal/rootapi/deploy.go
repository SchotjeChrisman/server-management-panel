package rootapi

import (
	"context"
	"time"
)

// The deploy operations pin the host keys of the git servers, make a domain's deploy key and
// deploy a domain from its git repository. Every rule of their fields is package deployrules'.
// One of them that is not done answers with a code alone in Error and the reason in Output, as
// the cron operations do: CodeInvalid, CodeUnreachable when git is not installed, CodeMissing
// when a git server is not pinned or the deploy key is gone, CodeBusy when a deployment of the
// account runs or two run on the server, and CodeFailed.

// DeployAnswerWait is how long the web part waits for the answer of deploy: the root service
// gives the deploy unit 920 seconds.
const DeployAnswerWait = 930 * time.Second

// GitHostsFields are the fields of write_git_hosts: every git server whose host keys are pinned.
type GitHostsFields struct {
	Hosts []GitHost `json:"hosts"`
}

// GitHost is one git server: its host, its port and its host key lines, each a key type, one
// space and the key.
type GitHost struct {
	Host string   `json:"host"`
	Port int      `json:"port"`
	Keys []string `json:"keys"`
}

// WriteGitHosts writes the known_hosts every account's git reads, and the ssh_config beside it.
func (client Client) WriteGitHosts(ctx context.Context, fields GitHostsFields) ([]string, error) {
	return client.change(ctx, WriteGitHosts, fields)
}

// DeployKeyFields are the fields of make_deploy_key. Replace removes the key there is and makes
// a new one.
type DeployKeyFields struct {
	Username string `json:"username"`
	Domain   string `json:"domain"`
	Replace  bool   `json:"replace"`
}

// DeployKey is the result of make_deploy_key: the public half, the base64 of an Ed25519 key.
type DeployKey struct {
	PublicKey string `json:"public_key"`
}

// MakeDeployKey makes the deploy key of a domain in its deploy folder when there is none, or a
// new one with Replace, and answers its public half.
func (client Client) MakeDeployKey(ctx context.Context, fields DeployKeyFields) (DeployKey, []string, error) {
	return changeAndRead[DeployKey](ctx, client, MakeDeployKey, fields)
}

// DeployFields are the fields of deploy. An empty Commit fetches the branch and deploys its
// newest commit; a commit deploys that one again without a fetch.
type DeployFields struct {
	Username   string `json:"username"`
	Domain     string `json:"domain"`
	Repository string `json:"repository"`
	Branch     string `json:"branch"`
	Commit     string `json:"commit"`
	Script     string `json:"script"`
}

// DeployResult is the result of deploy, which answers ok also for a deployment that failed.
type DeployResult struct {
	EndedWell bool `json:"ended_well"`
	// FailedStep is the step of package deployrules that failed; empty when the deployment
	// ended well or did not end in its time.
	FailedStep string `json:"failed_step"`
	// Commit and Message are what was checked out, as far as the deployment came.
	Commit  string `json:"commit"`
	Message string `json:"message"`
	// Output is the kept output of the steps.
	Output string `json:"output"`
}

// Deploy runs a deployment in the deploy unit as the account and waits for its end.
func (client Client) Deploy(ctx context.Context, fields DeployFields) (DeployResult, []string, error) {
	return changeAndRead[DeployResult](ctx, client.waitingForDeploy(), Deploy, fields)
}

// waitingForDeploy is the client for deploy, which waits for the deploy unit.
func (client Client) waitingForDeploy() Client {
	if client.answerWait == 0 {
		client.answerWait = DeployAnswerWait
	}
	return client
}
