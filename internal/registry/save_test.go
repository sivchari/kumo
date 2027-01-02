package registry

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestMemoryStorages_SaveWhatTheyChange reads the source of every service and
// fails for a MemoryStorage method that takes the write lock and never schedules
// a save, as what it changes is lost when the process is killed. A method that
// saves on some of its paths only passes.
func TestMemoryStorages_SaveWhatTheyChange(t *testing.T) {
	t.Parallel()

	// These take the write lock and change nothing that a snapshot holds.
	exempt := []string{
		"acm.SetPrivateCA",
		"acm.issuingCA",
		"acmpca.SetObjectStore",
		"acmpca.createdByToken",
		"autoscaling.CountResources",
		"autoscaling.DescribeLaunchConfigurations",
		"autoscaling.DescribeLifecycleHooks",
		"autoscaling.DescribeNotificationConfigurations",
		"autoscaling.DescribePolicies",
		"autoscaling.DescribeScalingActivities",
		"autoscaling.DescribeScheduledActions",
		"autoscaling.DescribeTags",
		"autoscaling.Group",
		"autoscaling.GroupOf",
		"autoscaling.Groups",
		"autoscaling.InstanceRefreshes",
		"autoscaling.Observations",
		"autoscaling.TakeMessages",
		"cloudwatch.SetSNSPublisher",
		"cloudwatch.cancelEvaluation",
		// The challenges of a sign-in are not persisted.
		"cognito.StartSRP",
		"dynamodb.SetObjectStore",
		// Lifecycle policy previews are not persisted.
		"ecr.StartLifecyclePolicyPreview",
		"eventbridge.SetFunctionInvoker",
		"eventbridge.SetQueueSender",
		"eventbridge.SetSNSPublisher",
		"eventbridge.SetStateMachineStarter",
		"eventbridge.SetStreamPublisher",
		"eventbridge.stopDeliveries",
		"kms.stopTimers",
		"sfn.attachCancel",
		"sfn.executionDone",
		// Message move tasks are not persisted.
		"sqs.CancelMessageMoveTask",
		"sqs.stopMoveTasks",
		"sqs.unwatch",
	}

	unsaved := unsavedOfServices(t)

	for _, name := range unsaved {
		if !slices.Contains(exempt, name) {
			t.Errorf("%s takes the write lock and schedules no save", name)
		}
	}

	// An entry that no longer applies would hide the next method of that name.
	for _, name := range exempt {
		if !slices.Contains(unsaved, name) {
			t.Errorf("%s is exempt without a reason to be", name)
		}
	}
}

// unsavedOfServices returns, as "service.Method", the unsaved methods of every
// service.
func unsavedOfServices(t *testing.T) []string {
	t.Helper()

	dirs, err := filepath.Glob(filepath.Join("..", "service", "*"))
	if err != nil {
		t.Fatalf("list services: %v", err)
	}

	var out []string

	for _, dir := range dirs {
		for _, method := range parseFuncs(t, dir).unsavedMethods() {
			out = append(out, filepath.Base(dir)+"."+method)
		}
	}

	return out
}

// funcs holds the functions of a package: methods of MemoryStorage as
// ".Name", functions as "Name".
type funcs map[string]*ast.FuncDecl

func parseFuncs(t *testing.T, dir string) funcs {
	t.Helper()

	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatalf("list %s: %v", dir, err)
	}

	out := funcs{}

	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}

		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", file, err)
		}

		for _, decl := range parsed.Decls {
			out.add(decl)
		}
	}

	return out
}

func (f funcs) add(decl ast.Decl) {
	fn, ok := decl.(*ast.FuncDecl)
	if !ok || fn.Body == nil {
		return
	}

	if fn.Recv == nil {
		f[fn.Name.Name] = fn

		return
	}

	if star, ok := fn.Recv.List[0].Type.(*ast.StarExpr); ok {
		if ident, ok := star.X.(*ast.Ident); ok && ident.Name == "MemoryStorage" {
			f["."+fn.Name.Name] = fn
		}
	}
}

// unsavedMethods returns the methods that take a lock of their storage for
// writing and reach no save, leaving out those that write and load the snapshot.
func (f funcs) unsavedMethods() []string {
	var out []string

	for key, fn := range f {
		name, isMethod := strings.CutPrefix(key, ".")
		if !isMethod || name == "MarshalJSON" || name == "UnmarshalJSON" {
			continue
		}

		if locksForWriting(fn) && !f.saves(key, map[string]bool{}) {
			out = append(out, name)
		}
	}

	slices.Sort(out)

	return out
}

// saves reports whether the function calls the storage package to save, itself
// or through the functions and methods of its package that it calls.
func (f funcs) saves(key string, seen map[string]bool) bool {
	fn := f[key]
	if fn == nil || seen[key] {
		return false
	}

	seen[key] = true
	recv := receiverName(fn)
	found := false

	ast.Inspect(fn.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return !found
		}

		switch callee := call.Fun.(type) {
		case *ast.Ident:
			found = found || f.saves(callee.Name, seen)
		case *ast.SelectorExpr:
			switch x, _ := callee.X.(*ast.Ident); {
			case x == nil:
			case x.Name == "storage":
				found = found || slices.Contains([]string{"Save", "SaveNow", "ScheduleSave"}, callee.Sel.Name)
			case x.Name == recv:
				found = found || f.saves("."+callee.Sel.Name, seen)
			}
		}

		return !found
	})

	return found
}

func receiverName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List[0].Names) == 0 {
		return ""
	}

	return fn.Recv.List[0].Names[0].Name
}

// locksForWriting reports whether the method calls Lock on a field of its
// receiver.
func locksForWriting(fn *ast.FuncDecl) bool {
	recv := receiverName(fn)
	found := false

	ast.Inspect(fn.Body, func(n ast.Node) bool {
		lock, ok := n.(*ast.SelectorExpr)
		if !ok || lock.Sel.Name != "Lock" {
			return true
		}

		if field, ok := lock.X.(*ast.SelectorExpr); ok {
			if x, ok := field.X.(*ast.Ident); ok && x.Name == recv {
				found = true
			}
		}

		return true
	})

	return found
}
