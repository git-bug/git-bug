package bugcmd

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/git-bug/git-bug/commands/bug/testenv"
	. "github.com/git-bug/git-bug/commands/cmdtest"
	"github.com/git-bug/git-bug/query"
)

func TestCompleteQuerySort(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		options   bugOptions
		orderBy   query.OrderBy
		direction query.OrderDirection
	}{
		{"default", "status:open", bugOptions{}, query.OrderByCreation, query.OrderAscending},
		{"query edit", "sort:edit-desc", bugOptions{}, query.OrderByEdit, query.OrderDescending},
		{"query creation", "sort:creation-desc", bugOptions{}, query.OrderByCreation, query.OrderDescending},
		{"query id", "sort:id-asc", bugOptions{}, query.OrderById, query.OrderAscending},
		{"by flag", "sort:edit-desc", bugOptions{sortBy: "creation", sortByChanged: true}, query.OrderByCreation, query.OrderDescending},
		{"direction flag", "sort:edit-desc", bugOptions{sortDirection: "asc", sortDirectionChanged: true}, query.OrderByEdit, query.OrderAscending},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			q, specified, err := query.ParseWithSorting(tc.input)
			require.NoError(t, err)
			// Supply the CLI defaults for flags that were not provided.
			if !tc.options.sortByChanged {
				tc.options.sortBy = "creation"
			}
			if !tc.options.sortDirectionChanged {
				tc.options.sortDirection = "asc"
			}
			require.NoError(t, completeQuery(q, tc.options, specified))
			require.Equal(t, tc.orderBy, q.OrderBy)
			require.Equal(t, tc.direction, q.OrderDirection)
		})
	}
}

func TestBugCommandSortFlags(t *testing.T) {
	tests := []struct {
		name          string
		flags         []string
		firstBugFirst bool
	}{
		{"query sort", nil, true},
		{"by flag", []string{"--by", "creation"}, false},
		{"direction flag", []string{"--direction", "asc"}, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env, firstID := testenv.NewTestEnvAndBug(t)

			second, _, err := env.Backend.Bugs().New(t.Context(), "second bug", "message")
			require.NoError(t, err)
			require.NoError(t, second.Commit(t.Context()))
			secondID := second.Id()

			// Editing the first bug makes creation and edit ordering disagree.
			first, err := env.Backend.Bugs().Resolve(t.Context(), firstID)
			require.NoError(t, err)
			_, _, err = first.AddComment(t.Context(), "later edit")
			require.NoError(t, err)
			require.NoError(t, first.Commit(t.Context()))

			cmd := NewBugCommand(env)
			// Parse real Cobra flags and run the command against the in-memory backend.
			args := append([]string{"sort:edit-desc", "--format", "id"}, tc.flags...)
			require.NoError(t, cmd.ParseFlags(args))
			require.NoError(t, cmd.RunE(cmd, cmd.Flags().Args()))

			want := []string{secondID.String(), firstID.String()}
			if tc.firstBugFirst {
				want[0], want[1] = want[1], want[0]
			}
			require.Equal(t, want, strings.Fields(env.Out.String()))
		})
	}
}

func Test_repairQuery(t *testing.T) {
	cases := []struct {
		args   []string
		output string
	}{
		{
			[]string{""},
			"",
		},
		{
			[]string{"foo"},
			"foo",
		},
		{
			[]string{"foo", "bar"},
			"foo bar",
		},
		{
			[]string{"foo bar", "baz"},
			"\"foo bar\" baz",
		},
		{
			[]string{"foo:bar", "baz"},
			"foo:bar baz",
		},
		{
			[]string{"foo:bar boo", "baz"},
			"foo:\"bar boo\" baz",
		},
	}

	for _, tc := range cases {
		require.Equal(t, tc.output, repairQuery(tc.args))
	}
}

func TestBug_Format(t *testing.T) {
	const expOrgMode = `#+TODO: OPEN | CLOSED
* OPEN   ` + ExpHumanId + ` [` + ExpOrgModeDate + `] John Doe: this is a bug title ::
** Last Edited: [` + ExpOrgModeDate + `]
** Actors:
: ` + ExpHumanId + ` John Doe
** Participants:
: ` + ExpHumanId + ` John Doe
`

	const expJson = `[
    {
        "id": "` + ExpId + `",
        "human_id": "` + ExpHumanId + `",
        "create_time": {
            "timestamp": ` + ExpTimestamp + `,
            "time": "` + ExpISO8601 + `",
            "lamport": 2
        },
        "edit_time": {
            "timestamp": ` + ExpTimestamp + `,
            "time": "` + ExpISO8601 + `",
            "lamport": 2
        },
        "status": "open",
        "labels": null,
        "title": "this is a bug title",
        "actors": [
            {
                "id": "` + ExpId + `",
                "human_id": "` + ExpHumanId + `",
                "name": "John Doe",
                "login": ""
            }
        ],
        "participants": [
            {
                "id": "` + ExpId + `",
                "human_id": "` + ExpHumanId + `",
                "name": "John Doe",
                "login": ""
            }
        ],
        "author": {
            "id": "` + ExpId + `",
            "human_id": "` + ExpHumanId + `",
            "name": "John Doe",
            "login": ""
        },
        "comments": 1,
        "metadata": {}
    }
]
`

	cases := []struct {
		format string
		exp    string
	}{
		{"default", ExpHumanId + "\topen\tthis is a bug title                      John Doe        \n"},
		{"plain", ExpHumanId + "\topen\tthis is a bug title\n"},
		{"id", ExpId + "\n"},
		{"org-mode", expOrgMode},
		{"json", expJson},
	}

	for _, testcase := range cases {
		t.Run(testcase.format, func(t *testing.T) {
			env, _ := testenv.NewTestEnvAndBug(t)

			opts := bugOptions{
				sortDirection:       "asc",
				sortBy:              "creation",
				outputFormat:        testcase.format,
				outputFormatChanged: true, // disable auto-detect
			}

			require.NoError(t, runBug(env, opts, []string{}))
			require.Regexp(t, MakeExpectedRegex(testcase.exp), env.Out.String())
		})
	}
}
