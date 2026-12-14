package strategy

import "testing"

func TestConditionTreeThreeValuedLogicAndLookahead(t *testing.T) {
	leaf := func(indicator string) Node {
		return Node{Indicator: indicator, Market: "spot", Window: "1h", Unit: "ratio", Compare: "gte", Value: "0.10"}
	}
	root := Node{Op: "OR", Children: []Node{leaf("I01.return"), leaf("I02.range")}}
	tree := Tree{Schema: 1, Scope: "spot", Clock: "close:1h", Mode: "strict", ConfirmWindows: 1, Root: root}
	if err := Validate(tree); err != nil {
		t.Fatal(err)
	}
	source := func(node Node) Observation {
		if node.Indicator == "I01.return" {
			return Observation{Value: "0.10", ObservedAt: 1, AvailableAt: 2}
		}
		return Observation{Value: "0.99", ObservedAt: 1, AvailableAt: 3}
	}
	for _, example := range []struct {
		op   string
		at   int64
		want Truth
	}{{"OR", 2, True}, {"AND", 2, Unknown}, {"AND", 1, Unknown}, {"AND", 3, True}, {"K_OF_N", 2, Unknown}} {
		root.Op = example.op
		root.Minimum = 2
		if got := Evaluate(root, example.at, source); got.Truth != example.want {
			t.Fatalf("%s at %d: %+v", example.op, example.at, got)
		}
	}
	tree.Root.Children[0].Unit = "USDT"
	if err := Validate(tree); err == nil {
		t.Fatal("accepted mismatched unit")
	}
	tree.Root = leaf("arbitrary_function")
	if err := Validate(tree); err == nil {
		t.Fatal("accepted unregistered indicator")
	}
}

func TestTenTemplatesCompileAndCanExplainUnknown(t *testing.T) {
	templates := Templates()
	if len(templates) != 10 {
		t.Fatalf("unexpected template count: %d", len(templates))
	}
	for _, one := range templates {
		if err := Validate(one.Tree); err != nil {
			t.Fatalf("%s: %v", one.ID, err)
		}
		if result := Evaluate(one.Tree.Root, 100, func(Node) Observation { return Observation{Reason: "missing sample"} }); result.Truth != Unknown {
			t.Fatalf("%s: %+v", one.ID, result)
		}
	}
}
