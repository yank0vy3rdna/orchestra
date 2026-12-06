package docker

import (
	"archive/tar"
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"strconv"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

// SessionNetwork is the user-defined bridge shared by session containers and
// the orchestra container, so orchestra can reach session ports by name
// (previews) and agents can reach the orchestra API.
var SessionNetwork = "orchestra-sessions"

// SessionSubnet is outside Docker's default address pools (172.17-31/16,
// 192.168/20): docker-in-docker networks created inside session containers
// use those pools and must not collide with the outer network.
const SessionSubnet = "10.213.0.0/16"

// EnsureNetwork creates the session network if it is missing.
func (r *Runtime) EnsureNetwork(ctx context.Context) error {
	if _, err := r.cli.NetworkInspect(ctx, SessionNetwork, client.NetworkInspectOptions{}); err == nil {
		return nil
	} else if !cerrdefs.IsNotFound(err) {
		return err
	}
	_, err := r.cli.NetworkCreate(ctx, SessionNetwork, client.NetworkCreateOptions{
		Driver: "bridge",
		IPAM:   &network.IPAM{Config: []network.IPAMConfig{{Subnet: netip.MustParsePrefix(SessionSubnet)}}},
	})
	if cerrdefs.IsConflict(err) {
		return nil
	}
	return err
}

// ConnectSessionNetwork attaches an existing container (created before the
// session network existed) to it.
func (r *Runtime) ConnectSessionNetwork(ctx context.Context, containerID string) error {
	res, err := r.cli.ContainerInspect(ctx, containerID, client.ContainerInspectOptions{})
	if err != nil {
		return err
	}
	if res.Container.NetworkSettings != nil {
		if _, ok := res.Container.NetworkSettings.Networks[SessionNetwork]; ok {
			return nil
		}
	}
	if err := r.EnsureNetwork(ctx); err != nil {
		return err
	}
	_, err = r.cli.NetworkConnect(ctx, SessionNetwork, client.NetworkConnectOptions{Container: containerID})
	return err
}

// Dial checks that something listens on host:port (container name on the
// session network).
func Dial(ctx context.Context, host string, port int) error {
	d := net.Dialer{Timeout: 3 * time.Second}
	c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return err
	}
	return c.Close()
}

// ReadDir copies regular files of a directory out of a container
// (non-recursive). Missing directory → empty result.
func (r *Runtime) ReadDir(ctx context.Context, containerID, dir string, maxFile int64) (map[string][]byte, error) {
	res, err := r.cli.CopyFromContainer(ctx, containerID, client.CopyFromContainerOptions{SourcePath: dir + "/."})
	if cerrdefs.IsNotFound(err) {
		return map[string][]byte{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer res.Content.Close()
	out := map[string][]byte{}
	tr := tar.NewReader(res.Content)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if h.Typeflag != tar.TypeReg || h.Size > maxFile {
			continue
		}
		name := h.Name
		for i := len(name) - 1; i >= 0; i-- {
			if name[i] == '/' {
				name = name[i+1:]
				break
			}
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			return nil, err
		}
		out[name] = b
	}
	return out, nil
}
