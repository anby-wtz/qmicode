package shell

import "testing"

func TestParseSlashInput(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantName string
		wantArgs []string
		isCmd    bool
		wantErr  bool
	}{
		{name: "plain command", input: "/lmodel foo", wantName: "/lmodel", wantArgs: []string{"foo"}, isCmd: true},
		{name: "no args", input: "/exit", wantName: "/exit", wantArgs: nil, isCmd: true},
		{name: "extra whitespace", input: "  /lsess   my  ", wantName: "/lsess", wantArgs: []string{"my"}, isCmd: true},
		{name: "single quotes preserve space", input: `/rensess 'my session'`, wantName: "/rensess", wantArgs: []string{"my session"}, isCmd: true},
		{name: "double quotes preserve space", input: `/attimg "a b.png" c.png`, wantName: "/attimg", wantArgs: []string{"a b.png", "c.png"}, isCmd: true},
		{name: "escaped quote in double quotes", input: `/rensess "a\"b"`, wantName: "/rensess", wantArgs: []string{`a"b`}, isCmd: true},
		{name: "escaped space outside quotes", input: `/attimg a\ b.png`, wantName: "/attimg", wantArgs: []string{"a b.png"}, isCmd: true},
		{name: "quoted segment joins token", input: `/lmodel pre"mid"post`, wantName: "/lmodel", wantArgs: []string{"premidpost"}, isCmd: true},
		{name: "empty quoted arg", input: `/rensess ''`, wantName: "/rensess", wantArgs: []string{""}, isCmd: true},
		{name: "unterminated single quote", input: `/lmodel 'foo`, wantErr: true, isCmd: true},
		{name: "unterminated double quote", input: `/lmodel "foo`, wantErr: true, isCmd: true},
		{name: "plain chat", input: "hello /lmodel foo", isCmd: false},
		{name: "empty input", input: "", isCmd: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			name, args, isCmd, err := parseSlashInput(tc.input)
			if (err != nil) != tc.wantErr {
				t.Fatalf("parseSlashInput(%q) error = %v, wantErr %v", tc.input, err, tc.wantErr)
			}
			if isCmd != tc.isCmd {
				t.Fatalf("parseSlashInput(%q) isCommand = %v, want %v", tc.input, isCmd, tc.isCmd)
			}
			if tc.wantErr {
				return
			}
			if name != tc.wantName {
				t.Errorf("parseSlashInput(%q) name = %q, want %q", tc.input, name, tc.wantName)
			}
			if len(args) != len(tc.wantArgs) {
				t.Fatalf("parseSlashInput(%q) args = %v, want %v", tc.input, args, tc.wantArgs)
			}
			for i := range tc.wantArgs {
				if args[i] != tc.wantArgs[i] {
					t.Errorf("parseSlashInput(%q) args[%d] = %q, want %q", tc.input, i, args[i], tc.wantArgs[i])
				}
			}
		})
	}
}
