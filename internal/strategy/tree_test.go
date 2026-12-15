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

func TestTemplatesCompileAndCanExplainUnknown(t *testing.T) {
	templates := Templates()
	if len(templates) != 11 {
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

func TestInitialTemplateEvidence(t *testing.T) {
	type sample struct {
		indicator, market, window, value string
	}
	cases := []struct {
		id           string
		confirm      int
		hit          []sample
		counter      sample
		missing      sample
	}{
		{"S001", 1, []sample{{"I02.range", "spot", "7d", "0.149"}, {"I02.position", "spot", "30d", "0.35"}, {"I17.large_net", "spot", "24h", "1"}, {"I10.volume_rank", "spot", "4h", "0.95"}}, sample{"I02.range", "spot", "7d", "0.15"}, sample{"I10.volume_rank", "spot", "4h", ""}},
		{"S002", 1, []sample{{"I02.position", "spot", "30d", "0.30"}, {"volume_streak", "spot", "1h", "3"}, {"I09.volume_ratio", "spot", "1h", "1.5"}}, sample{"I09.volume_ratio", "spot", "1h", "3"}, sample{"volume_streak", "spot", "1h", ""}},
		{"S003", 3, []sample{{"I17.large_net", "spot", "5m", "1"}, {"I17.large_share", "spot", "5m", "0.30"}}, sample{"I17.large_share", "spot", "5m", "0.299"}, sample{"I17.large_net", "spot", "5m", ""}},
		{"S009", 1, []sample{{"I02.prior_range", "spot", "24h", "0.099"}, {"cross_prior_high", "spot", "1h", "1"}, {"I09.volume_ratio", "spot", "1h", "2"}}, sample{"cross_prior_high", "spot", "1h", "0"}, sample{"I02.prior_range", "spot", "24h", ""}},
		{"S015", 1, []sample{{"I26", "perpetual", "15m", "0.051"}, {"I10.oi_growth_rank", "perpetual", "15m", "0.95"}}, sample{"I26", "perpetual", "15m", "0.05"}, sample{"I10.oi_growth_rank", "perpetual", "15m", ""}},
		{"S016", 1, []sample{{"I02.range", "spot", "1h", "0.019"}, {"I26", "perpetual", "1h", "0.10"}}, sample{"I02.range", "spot", "1h", "0.02"}, sample{"I26", "perpetual", "1h", ""}},
		{"S020", 2, []sample{{"I30.balance", "spot", "5m", "-0.20"}, {"I30.balance", "perpetual", "5m", "0.20"}}, sample{"I30.balance", "perpetual", "5m", "-0.20"}, sample{"I30.balance", "perpetual", "5m", ""}},
		{"S022", 1, []sample{{"I37.official_policy", "asset", "1m", "70"}}, sample{"I37.official_policy", "asset", "1m", "69"}, sample{"I37.official_policy", "asset", "1m", ""}},
		{"S026", 1, []sample{{"I01.return", "spot", "5m", "-0.05"}, {"I09.volume_ratio", "spot", "5m", "3"}, {"related_news", "asset", "2h", "0"}}, sample{"related_news", "asset", "2h", "1"}, sample{"related_news", "asset", "2h", ""}},
		{"S031", 1, []sample{{"I01.return", "spot", "5m", "-0.03"}, {"I17.large_net", "spot", "5m", "-1"}, {"taker_sell_share", "spot", "5m", "0.70"}, {"I09.volume_ratio", "spot", "5m", "2"}}, sample{"I17.large_net", "spot", "5m", "0"}, sample{"taker_sell_share", "spot", "5m", ""}},
	}
	registered := make(map[string]Tree)
	for _, template := range Templates() {
		registered[template.ID] = template.Tree
	}
	for _, example := range cases {
		t.Run(example.id, func(t *testing.T) {
			tree, exists := registered[example.id]
			if !exists || tree.ConfirmWindows != example.confirm || (tree.Final != nil) != (example.id == "S003") {
				t.Fatalf("incorrect template confirmation: %+v", tree)
			}
			for _, scenario := range []struct {
				name        string
				override    sample
				availableAt int64
				want        Truth
			}{
				{"hit", sample{}, 99, True},
				{"no hit", example.counter, 99, False},
				{"missing window or source", example.missing, 99, Unknown},
				{"not yet available", example.counter, 101, Unknown},
			} {
				t.Run(scenario.name, func(t *testing.T) {
					matches := func(node Node, item sample) bool {
						return node.Indicator == item.indicator && node.Market == item.market && node.Window == item.window
					}
					read := func(node Node) Observation {
						if matches(node, scenario.override) {
							if scenario.override.value == "" {
								return Observation{Reason: "window or source incomplete"}
							}
							return Observation{Value: scenario.override.value, ObservedAt: 98, AvailableAt: scenario.availableAt}
						}
						for _, item := range example.hit {
							if matches(node, item) {
								return Observation{Value: item.value, ObservedAt: 98, AvailableAt: 99}
							}
						}
						t.Fatalf("unexpected indicator, market or window: %+v", node)
						return Observation{}
					}
					root := tree.Root
					if tree.Final != nil {
						root = and(root, *tree.Final)
					}
					if got := Evaluate(root, 100, read); got.Truth != scenario.want {
						t.Fatalf("truth = %s, want %s; %+v", got.Truth, scenario.want, got)
					}
				})
			}
		})
	}
}
