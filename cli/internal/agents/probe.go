package agents

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// reachScript opens a connection to each host and port it is given. What it
// writes to the termination log needs no access to the pod's logs.
const reachScript = `failed=0
while [ $# -gt 0 ]; do
  if ! getent ahosts "$1" >/dev/null; then why="does not resolve"
  elif timeout 10 bash -c 'exec 3<>"/dev/tcp/$0/$1"' "$1" "$2" 2>/dev/null; then why=""
  else why="does not answer"; fi
  [ -z "$why" ] || { echo "$1:$2 $why" >>/dev/termination-log; failed=1; }
  shift 2
done
exit $failed`

// errCheck is a check that could not run, and so says nothing of the network.
var errCheck = errors.New("the network check could not run")

// Reach checks from a pod of the cluster that each address (host:port) takes a
// connection. image is one the cluster needs anyway, with bash.
func (r Remote) Reach(ctx context.Context, image string, addresses ...string) error {
	ctx, stop := context.WithTimeout(ctx, 3*time.Minute)
	defer stop()
	args := []string{"-c", reachScript, "check"}
	for _, a := range addresses {
		host, port, err := net.SplitHostPort(a)
		if err != nil {
			return err
		}
		args = append(args, host, port)
	}
	no, yes, seconds, now := false, true, int64(120), int64(0)
	pods := r.Kube.CoreV1().Pods(r.Namespace)
	pod, err := pods.Create(ctx, &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: fmt.Sprintf("argocd-agent-check-%x", time.Now().UnixNano()), Namespace: r.Namespace, Labels: map[string]string{"app.kubernetes.io/name": "argocd-agent-check"}},
		Spec: corev1.PodSpec{
			RestartPolicy: corev1.RestartPolicyNever, ActiveDeadlineSeconds: &seconds, AutomountServiceAccountToken: &no,
			SecurityContext: &corev1.PodSecurityContext{RunAsNonRoot: &yes, SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault}},
			Containers: []corev1.Container{{
				Name: "check", Image: image, Command: []string{"bash"}, Args: args,
				Resources:       corev1.ResourceRequirements{Requests: quantities("10m", "32Mi"), Limits: quantities("100m", "64Mi")},
				SecurityContext: &corev1.SecurityContext{AllowPrivilegeEscalation: &no, ReadOnlyRootFilesystem: &yes, Capabilities: &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}}},
			}},
		},
	}, metav1.CreateOptions{})
	if err != nil {
		return fmt.Errorf("%w: %w", errCheck, err)
	}
	defer func() {
		ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer stop()
		_ = pods.Delete(ctx, pod.Name, metav1.DeleteOptions{GracePeriodSeconds: &now})
	}()
	why := "its pod did not start"
	for {
		p, err := pods.Get(ctx, pod.Name, metav1.GetOptions{})
		if err == nil {
			for _, c := range p.Status.ContainerStatuses {
				if w := c.State.Waiting; w != nil && w.Reason != "" {
					why = "its pod waits: " + w.Reason
				}
				if done := c.State.Terminated; done != nil && p.Status.Phase == corev1.PodFailed && done.Message != "" {
					return fmt.Errorf("from the cluster, %s", strings.ReplaceAll(strings.TrimSpace(done.Message), "\n", "; "))
				}
			}
			switch p.Status.Phase {
			case corev1.PodSucceeded:
				return nil
			case corev1.PodFailed:
				return fmt.Errorf("%w: its pod failed: %s", errCheck, p.Status.Reason)
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%w: %s", errCheck, why)
		case <-time.After(poll):
		}
	}
}
