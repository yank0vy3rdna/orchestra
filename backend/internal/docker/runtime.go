// Package docker wraps the Docker Engine API for session containers.
package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

const (
	AgentUser = "agent"
	AgentUID  = 1000
	AgentGID  = 1000
	AgentHome = "/home/agent"
	Workspace = "/home/agent/workspace"
	LabelKey  = "orchestra.session"
)

type Runtime struct {
	cli *client.Client
}

func New() (*Runtime, error) {
	cli, err := client.New(client.FromEnv)
	if err != nil {
		return nil, err
	}
	return &Runtime{cli: cli}, nil
}

func (r *Runtime) Ping(ctx context.Context) error {
	_, err := r.cli.Ping(ctx, client.PingOptions{})
	return err
}

func (r *Runtime) ImageExists(ctx context.Context, image string) bool {
	_, err := r.cli.ImageInspect(ctx, image)
	return err == nil
}

// SessionSpec describes a session container.
type SessionSpec struct {
	SessionID int64
	Image     string
	DinD      bool
	MemoryMB  int
	CPUs      float64
}

func HomeVolume(id int64) string   { return fmt.Sprintf("orchestra-s%d-home", id) }
func DockerVolume(id int64) string { return fmt.Sprintf("orchestra-s%d-docker", id) }
func ContainerName(id int64) string {
	return fmt.Sprintf("orchestra-session-%d", id)
}

// CreateSession creates (but does not start) a session container.
func (r *Runtime) CreateSession(ctx context.Context, spec SessionSpec) (string, error) {
	binds := []string{HomeVolume(spec.SessionID) + ":" + AgentHome}
	env := []string{"ORCHESTRA_SESSION_ID=" + fmt.Sprint(spec.SessionID)}
	if spec.DinD {
		binds = append(binds, DockerVolume(spec.SessionID)+":/var/lib/docker")
		env = append(env, "ORCHESTRA_DIND=1")
	}
	if err := r.EnsureNetwork(ctx); err != nil {
		return "", err
	}
	host := &container.HostConfig{
		NetworkMode: container.NetworkMode(SessionNetwork),
		Binds:       binds,
		Privileged:  spec.DinD, // required for docker-in-docker
		Resources: container.Resources{
			Memory:   int64(spec.MemoryMB) * 1024 * 1024,
			NanoCPUs: int64(spec.CPUs * 1e9),
		},
		ExtraHosts: []string{"host.docker.internal:host-gateway"},
	}
	if spec.MemoryMB == 0 {
		host.Resources.Memory = 0
	}
	res, err := r.cli.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name: ContainerName(spec.SessionID),
		Config: &container.Config{
			Image:    spec.Image,
			Hostname: fmt.Sprintf("session-%d", spec.SessionID),
			Env:      env,
			Labels:   map[string]string{LabelKey: fmt.Sprint(spec.SessionID)},
		},
		HostConfig: host,
	})
	if err != nil {
		return "", err
	}
	return res.ID, nil
}

func (r *Runtime) Start(ctx context.Context, id string) error {
	_, err := r.cli.ContainerStart(ctx, id, client.ContainerStartOptions{})
	return err
}

func (r *Runtime) Stop(ctx context.Context, id string) error {
	t := 10
	_, err := r.cli.ContainerStop(ctx, id, client.ContainerStopOptions{Timeout: &t})
	if cerrdefs.IsNotFound(err) {
		return nil
	}
	return err
}

// RemoveSession removes the container and its volumes.
func (r *Runtime) RemoveSession(ctx context.Context, containerID string, sessionID int64) error {
	if containerID != "" {
		if _, err := r.cli.ContainerRemove(ctx, containerID, client.ContainerRemoveOptions{Force: true, RemoveVolumes: true}); err != nil && !cerrdefs.IsNotFound(err) {
			return err
		}
	}
	for _, v := range []string{HomeVolume(sessionID), DockerVolume(sessionID)} {
		if _, err := r.cli.VolumeRemove(ctx, v, client.VolumeRemoveOptions{Force: true}); err != nil && !cerrdefs.IsNotFound(err) {
			return err
		}
	}
	return nil
}

// State reports whether the container exists and is running.
func (r *Runtime) State(ctx context.Context, id string) (exists, running bool, err error) {
	if id == "" {
		return false, false, nil
	}
	res, err := r.cli.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if cerrdefs.IsNotFound(err) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	return true, res.Container.State != nil && res.Container.State.Running, nil
}

// File is a file to copy into a container.
type File struct {
	Path    string // absolute
	Content []byte
	Mode    int64
}

// WriteFiles copies files into the container, owned by the agent user.
// Parent directories are created (owned by agent too).
func (r *Runtime) WriteFiles(ctx context.Context, id string, files []File) error {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	dirs := map[string]bool{}
	for _, f := range files {
		// create parent dirs under the home directory with agent ownership
		var parents []string
		for d := path.Dir(f.Path); strings.HasPrefix(d, AgentHome+"/") && !dirs[d]; d = path.Dir(d) {
			dirs[d] = true
			parents = append([]string{d}, parents...)
		}
		for _, d := range parents {
			mode := int64(0o755)
			if strings.HasSuffix(d, "/.ssh") || strings.HasSuffix(d, "/.orchestra/secrets") {
				mode = 0o700
			}
			if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: strings.TrimPrefix(d, "/") + "/", Mode: mode,
				Uid: AgentUID, Gid: AgentGID, ModTime: time.Now()}); err != nil {
				return err
			}
		}
		mode := f.Mode
		if mode == 0 {
			mode = 0o644
		}
		if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: strings.TrimPrefix(f.Path, "/"), Mode: mode,
			Size: int64(len(f.Content)), Uid: AgentUID, Gid: AgentGID, ModTime: time.Now()}); err != nil {
			return err
		}
		if _, err := tw.Write(f.Content); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	_, err := r.cli.CopyToContainer(ctx, id, client.CopyToContainerOptions{
		DestinationPath: "/", Content: &buf, AllowOverwriteDirWithFile: false, CopyUIDGID: true,
	})
	return err
}

// ExecOpts configures a command executed inside a container.
type ExecOpts struct {
	Cmd     []string
	Env     []string
	User    string // defaults to agent
	WorkDir string
	Stdin   io.Reader
}

// Process is a running non-TTY exec.
type Process struct {
	r      *Runtime
	execID string
	Stdout io.Reader
	Stderr io.Reader
	done   chan struct{}
	conn   *client.HijackedResponse
}

// Exec starts a command and streams its stdout/stderr.
func (r *Runtime) Exec(ctx context.Context, id string, o ExecOpts) (*Process, error) {
	if o.User == "" {
		o.User = AgentUser
	}
	cr, err := r.cli.ExecCreate(ctx, id, client.ExecCreateOptions{
		User: o.User, Cmd: o.Cmd, Env: o.Env, WorkingDir: o.WorkDir,
		AttachStdout: true, AttachStderr: true, AttachStdin: o.Stdin != nil,
	})
	if err != nil {
		return nil, err
	}
	at, err := r.cli.ExecAttach(ctx, cr.ID, client.ExecAttachOptions{})
	if err != nil {
		return nil, err
	}
	conn := at.HijackedResponse
	outR, outW := io.Pipe()
	errR, errW := io.Pipe()
	p := &Process{r: r, execID: cr.ID, Stdout: outR, Stderr: errR, done: make(chan struct{}), conn: &conn}
	if o.Stdin != nil {
		go func() {
			_, _ = io.Copy(conn.Conn, o.Stdin)
			_ = conn.CloseWrite()
		}()
	}
	go func() {
		_, err := stdcopy.StdCopy(outW, errW, conn.Reader)
		outW.CloseWithError(err)
		errW.CloseWithError(err)
		close(p.done)
	}()
	return p, nil
}

// Wait waits until output is drained and returns the exit code.
func (p *Process) Wait(ctx context.Context) (int, error) {
	select {
	case <-p.done:
	case <-ctx.Done():
		p.conn.Close()
		return -1, ctx.Err()
	}
	p.conn.Close()
	// exec may report running for a brief moment after streams close
	for i := 0; i < 50; i++ {
		res, err := p.r.cli.ExecInspect(context.Background(), p.execID, client.ExecInspectOptions{})
		if err != nil {
			return -1, err
		}
		if !res.Running {
			return res.ExitCode, nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return -1, errors.New("exec did not finish")
}

// Run executes a command and collects its output.
func (r *Runtime) Run(ctx context.Context, id string, o ExecOpts) (stdout, stderr string, code int, err error) {
	p, err := r.Exec(ctx, id, o)
	if err != nil {
		return "", "", -1, err
	}
	var ob, eb bytes.Buffer
	doneOut := make(chan struct{})
	go func() { io.Copy(&ob, p.Stdout); close(doneOut) }()
	io.Copy(&eb, p.Stderr)
	<-doneOut
	code, err = p.Wait(ctx)
	return ob.String(), eb.String(), code, err
}

// TTY is an interactive exec with a pseudo terminal.
type TTY struct {
	r      *Runtime
	ExecID string
	Conn   io.ReadWriteCloser
	Reader io.Reader
}

func (r *Runtime) ExecTTY(ctx context.Context, id string, o ExecOpts, rows, cols uint) (*TTY, error) {
	if o.User == "" {
		o.User = AgentUser
	}
	cr, err := r.cli.ExecCreate(ctx, id, client.ExecCreateOptions{
		User: o.User, Cmd: o.Cmd, Env: o.Env, WorkingDir: o.WorkDir, TTY: true,
		AttachStdin: true, AttachStdout: true, AttachStderr: true,
		ConsoleSize: client.ConsoleSize{Height: rows, Width: cols},
	})
	if err != nil {
		return nil, err
	}
	at, err := r.cli.ExecAttach(ctx, cr.ID, client.ExecAttachOptions{TTY: true, ConsoleSize: client.ConsoleSize{Height: rows, Width: cols}})
	if err != nil {
		return nil, err
	}
	return &TTY{r: r, ExecID: cr.ID, Conn: at.Conn, Reader: at.Reader}, nil
}

func (t *TTY) Resize(ctx context.Context, rows, cols uint) error {
	_, err := t.r.cli.ExecResize(ctx, t.ExecID, client.ExecResizeOptions{Height: rows, Width: cols})
	return err
}

func (t *TTY) Running(ctx context.Context) bool {
	res, err := t.r.cli.ExecInspect(ctx, t.ExecID, client.ExecInspectOptions{})
	return err == nil && res.Running
}

// RemoveByName force-removes a container by name, ignoring not found.
func (r *Runtime) RemoveByName(ctx context.Context, name string) {
	_, _ = r.cli.ContainerRemove(ctx, name, client.ContainerRemoveOptions{Force: true})
}

// CreateUtility creates and starts a throwaway container (used for the Claude
// login flow) that removes itself on stop.
func (r *Runtime) CreateUtility(ctx context.Context, image, name string) (string, error) {
	r.RemoveByName(ctx, name)
	res, err := r.cli.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name:       name,
		Config:     &container.Config{Image: image, Labels: map[string]string{"orchestra.utility": "1"}},
		HostConfig: &container.HostConfig{AutoRemove: true},
	})
	if err != nil {
		return "", err
	}
	if err := r.Start(ctx, res.ID); err != nil {
		return "", err
	}
	return res.ID, nil
}
