//go:build integration

package integration

import (
	"testing"

	"github.com/sivchari/golden"
)

// The ECS commands send their structured flags, as shorthand and as JSON, and
// the ones set to zero or false.
func TestCLI_ECS_Service(t *testing.T) {
	name := uniqueECSName("cli")
	got := map[string]any{}
	// Each is the part of the output named by the keys.
	read := func(out []byte, keys ...string) any {
		t.Helper()

		var value any = decodeCLIJSON(t, out)
		for _, key := range keys {
			if list, ok := value.([]any); ok && len(list) > 0 {
				value = list[0]
			}

			object, ok := value.(map[string]any)
			if !ok {
				return nil
			}

			value = object[key]
		}

		return value
	}
	t.Cleanup(func() {
		_, _, _ = runCLIExpectError(t, "ecs", "delete-service", "--cluster", name, "--service", "web", "--force")
		_, _, _ = runCLIExpectError(t, "ecs", "delete-cluster", "--cluster", name)
	})

	registered := runCLI(t, "ecs", "register-task-definition", "--family", name,
		"--container-definitions", `[{"name":"web","image":"nginx","portMappings":[{"containerPort":80}]}]`,
		"--network-mode", "awsvpc", "--requires-compatibilities", "FARGATE", "--cpu", "256", "--memory", "512")
	got["1 ports"] = read(registered, "TaskDefinition", "ContainerDefinitions", "PortMappings")

	runCLI(t, "ecs", "create-cluster", "--cluster-name", name,
		"--settings", "name=containerInsights,value=enabled", "--tags", "key=env,value=test")

	cluster := runCLI(t, "ecs", "describe-clusters", "--clusters", name, "--include", "SETTINGS", "--include", "TAGS")
	got["2 settings"] = read(cluster, "Clusters", "Settings")
	got["2 tags"] = read(cluster, "Clusters", "Tags")

	describe := func(step string) {
		t.Helper()

		out := runCLI(t, "ecs", "describe-services", "--cluster", name, "--services", "web")
		got[step] = map[string]any{
			"desired": read(out, "Services", "DesiredCount"),
			"running": read(out, "Services", "RunningCount"),
			"managed": read(out, "Services", "EnableECSManagedTags"),
			"subnets": read(out, "Services", "NetworkConfiguration", "AwsvpcConfiguration", "Subnets"),
		}
	}

	runCLI(t, "ecs", "create-service", "--cluster", name, "--service-name", "web", "--task-definition", name,
		"--desired-count", "1", "--launch-type", "FARGATE", "--enable-ecs-managed-tags",
		"--network-configuration", `{"awsvpcConfiguration":{"subnets":["subnet-cli"]}}`)
	describe("3 created")

	runCLI(t, "ecs", "update-service", "--cluster", name, "--service", "web",
		"--desired-count", "0", "--no-enable-ecs-managed-tags")
	describe("4 scaled to zero")

	golden.New(t).Assert(t.Name(), got)
}
