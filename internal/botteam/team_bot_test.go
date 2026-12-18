package botteam

import (
	"encoding/json"
	"testing"
)

func validTeamBot() *TeamBot {
	return &TeamBot{
		ID:      "support-team",
		Name:    "Support Team",
		Mission: "Resolve customer issues within 24 hours.",
		Roster: []RosterEntry{
			{BotID: "support-1", Role: RosterRoleCaptain},
			{BotID: "image-1", Role: RosterRoleMember},
		},
	}
}

func TestTeamBotValidate(t *testing.T) {
	team := validTeamBot()
	if err := team.Validate(); err != nil {
		t.Fatalf("valid team bot rejected: %v", err)
	}
	normalized := team.Normalized()
	if normalized.ID != "support-team" || normalized.Name != "Support Team" ||
		normalized.Mission != "Resolve customer issues within 24 hours." {
		t.Fatalf("normalized team bot = %+v", normalized)
	}

	invalid := []struct {
		name string
		edit func(*TeamBot)
		code string
	}{
		{"missing id", func(tb *TeamBot) { tb.ID = "" }, CodeMissingID},
		{"invalid id", func(tb *TeamBot) { tb.ID = "has space" }, CodeInvalidID},
		{"missing name", func(tb *TeamBot) { tb.Name = " " }, CodeMissingName},
		{"missing mission", func(tb *TeamBot) { tb.Mission = " " }, CodeMissingMission},
		{"empty roster", func(tb *TeamBot) { tb.Roster = nil }, CodeEmptyRoster},
		{"missing captain", func(tb *TeamBot) {
			tb.Roster = []RosterEntry{{BotID: "image-1", Role: RosterRoleMember}}
		}, CodeMissingCaptain},
		{"missing seat bot", func(tb *TeamBot) {
			tb.Roster = append(tb.Roster, RosterEntry{Role: RosterRoleMember})
		}, CodeMissingID},
		{"invalid seat role", func(tb *TeamBot) {
			tb.Roster = append(tb.Roster, RosterEntry{BotID: "ops-1", Role: "lead"})
		}, CodeInvalidRosterRole},
		{"empty seat role", func(tb *TeamBot) {
			tb.Roster = append(tb.Roster, RosterEntry{BotID: "ops-1"})
		}, CodeInvalidRosterRole},
		{"duplicate seat", func(tb *TeamBot) {
			tb.Roster = append(tb.Roster, RosterEntry{BotID: "support-1", Role: RosterRoleMember})
		}, CodeDuplicateRosterBot},
	}
	for _, test := range invalid {
		candidate := validTeamBot()
		test.edit(candidate)
		if err := candidate.Validate(); !HasCode(err, test.code) {
			t.Fatalf("%s: err = %v, want code %s", test.name, err, test.code)
		}
	}
}

func TestTeamBotValidateWithBots(t *testing.T) {
	team := validTeamBot()
	known := map[string]bool{"support-1": true, "image-1": true}
	if err := team.ValidateWithBots(func(id string) bool { return known[id] }); err != nil {
		t.Fatalf("known roster rejected: %v", err)
	}
	if err := team.ValidateWithBots(func(id string) bool { return id != "image-1" }); !HasCode(err, CodeBotNotFound) {
		t.Fatalf("unknown roster bot: %v", err)
	}
	if err := team.ValidateWithBots(nil); err != nil {
		t.Fatalf("nil lookup rejected: %v", err)
	}
}

func TestTeamBotHashIsDeterministic(t *testing.T) {
	first := validTeamBot()
	second := validTeamBot()
	if first.Hash() != second.Hash() {
		t.Fatalf("same content hashed differently: %s vs %s", first.Hash(), second.Hash())
	}

	reversed := validTeamBot()
	reversed.Roster = []RosterEntry{reversed.Roster[1], reversed.Roster[0]}
	if first.Hash() != reversed.Hash() {
		t.Fatalf("roster order changed the hash: %s vs %s", first.Hash(), reversed.Hash())
	}

	changed := validTeamBot()
	changed.Mission = "A different mission."
	if first.Hash() == changed.Hash() {
		t.Fatal("changing the mission did not change the hash")
	}

	archived := validTeamBot()
	archived.Archived = true
	if first.Hash() != archived.Hash() {
		t.Fatal("archiving changed the content hash")
	}

	// Pin the canonical vector: a cross-process or cross-machine change to the
	// domain separation or canonical form must fail loudly.
	const want = "3bfdc5e464f570af686391b295de7d6fd5994588f62b756452fc11af3e1b7951"
	if got := first.Hash(); got != want {
		t.Fatalf("hash = %s, want %s", got, want)
	}
}

func TestTeamBotActiveCaptainAndMemberSeats(t *testing.T) {
	team := NewTeamBot("support-team", "Support", "Resolve tickets.")
	team.Roster = []RosterEntry{
		{BotID: "member-a", Role: RosterRoleMember},
		{BotID: "captain-first", Role: RosterRoleCaptain},
		{BotID: "captain-second", Role: RosterRoleCaptain},
		{BotID: "member-b", Role: RosterRoleMember},
	}
	team.Seal()
	if err := team.Validate(); err != nil {
		t.Fatalf("multi-captain team rejected: %v", err)
	}
	// The active captain is the first captain in roster order, not the first
	// seat and not the alphabetically first id.
	if got := team.ActiveCaptainID(); got != "captain-first" {
		t.Fatalf("active captain = %q, want captain-first", got)
	}
	members := team.MemberSeats()
	if len(members) != 3 {
		t.Fatalf("member seats = %+v, want three seats", members)
	}
	// Later captains are ordinary member tools; the active captain is not its
	// own tool.
	want := []struct {
		botID string
		role  RosterRole
	}{
		{"member-a", RosterRoleMember},
		{"captain-second", RosterRoleCaptain},
		{"member-b", RosterRoleMember},
	}
	for index, seat := range members {
		if seat.BotID != want[index].botID || seat.Role != want[index].role {
			t.Fatalf("member seat[%d] = %+v, want %+v", index, seat, want[index])
		}
	}
	if team.HasMemberSeat("captain-first") {
		t.Fatal("the active captain is exposed as its own member tool")
	}
	if !team.HasMemberSeat("captain-second") || !team.HasMemberSeat("member-a") {
		t.Fatal("a non-active seat is not exposed as a member tool")
	}
	if team.HasMemberSeat("gpt-4o") {
		t.Fatal("a bot outside the roster was treated as a member")
	}

	// Roster order decides the active captain: moving the second captain first
	// changes the active captain while the content stays a valid team.
	team.Roster = []RosterEntry{
		{BotID: "captain-second", Role: RosterRoleCaptain},
		{BotID: "captain-first", Role: RosterRoleCaptain},
		{BotID: "member-a", Role: RosterRoleMember},
	}
	team.Seal()
	if got := team.ActiveCaptainID(); got != "captain-second" {
		t.Fatalf("reordered active captain = %q, want captain-second", got)
	}
	if !team.HasMemberSeat("captain-first") {
		t.Fatal("the former active captain is not a member tool after the reorder")
	}
}

// TestTeamBotFreeRosterEdits pins task 2.1's free add/remove/replace: a team may
// change its members at will as long as one captain remains. Bare models are not
// representable: a roster seat is a Bot id, and an invalid id is refused.
func TestTeamBotFreeRosterEdits(t *testing.T) {
	team := NewTeamBot("support-team", "Support", "Resolve tickets.")
	team.Roster = []RosterEntry{
		{BotID: "captain", Role: RosterRoleCaptain},
		{BotID: "member-a", Role: RosterRoleMember},
		{BotID: "member-b", Role: RosterRoleMember},
	}
	team.Seal()
	if err := team.Validate(); err != nil {
		t.Fatalf("initial team rejected: %v", err)
	}

	// Replace a member with another Bot, then remove the other member.
	team.Roster = []RosterEntry{
		{BotID: "captain", Role: RosterRoleCaptain},
		{BotID: "member-c", Role: RosterRoleMember},
	}
	team.Seal()
	if err := team.Validate(); err != nil {
		t.Fatalf("replaced roster rejected: %v", err)
	}
	if seats := team.MemberSeats(); len(seats) != 1 || seats[0].BotID != "member-c" {
		t.Fatalf("member seats after replace = %+v", seats)
	}

	// Add a member back: a team is not frozen to its original roster.
	team.Roster = append(team.Roster, RosterEntry{BotID: "member-d", Role: RosterRoleMember})
	team.Seal()
	if err := team.Validate(); err != nil {
		t.Fatalf("added member rejected: %v", err)
	}

	// Removing the last captain is the one edit the domain refuses.
	team.Roster = []RosterEntry{{BotID: "member-d", Role: RosterRoleMember}}
	team.Seal()
	if err := team.Validate(); !HasCode(err, CodeMissingCaptain) {
		t.Fatalf("captainless roster: err = %v, want %s", err, CodeMissingCaptain)
	}

	// A bare model id is not a Bot seat; the roster validator only accepts a
	// Bot handle, so an id that cannot name a Bot is refused before execution.
	bare := NewTeamBot("support-team", "Support", "Resolve tickets.")
	bare.Roster = []RosterEntry{
		{BotID: "captain", Role: RosterRoleCaptain},
		{BotID: "provider/model:latest", Role: RosterRoleMember},
	}
	bare.Seal()
	if err := bare.Validate(); !HasCode(err, CodeInvalidID) {
		t.Fatalf("bare model seat: err = %v, want %s", err, CodeInvalidID)
	}
}

func TestTeamBotSeal(t *testing.T) {
	team := validTeamBot()
	if team.Sealed() {
		t.Fatal("new team bot is sealed")
	}
	before := team.Hash()
	team.Seal()
	if !team.Sealed() {
		t.Fatal("Seal did not stamp the team bot")
	}
	if team.Revision() != 1 {
		t.Fatalf("revision = %d, want 1", team.Revision())
	}
	if got := team.Hash(); got != before {
		t.Fatalf("sealing changed the content hash: %s vs %s", before, got)
	}
	if err := team.Validate(); err != nil {
		t.Fatalf("sealed team bot rejected: %v", err)
	}

	// Re-sealing unchanged content advances the revision but not the hash.
	team.Seal()
	if team.Revision() != 2 {
		t.Fatalf("revision after second seal = %d, want 2", team.Revision())
	}
	if got := team.Hash(); got != before {
		t.Fatalf("re-sealing changed the content hash: %s vs %s", before, got)
	}

	// Editing after sealing is detectable: the stored hash no longer matches.
	team.Mission = "Changed without sealing."
	if err := team.Validate(); !HasCode(err, CodeHashMismatch) {
		t.Fatalf("edited sealed team bot: %v", err)
	}
}

func TestTeamBotJSONRoundTrip(t *testing.T) {
	team := validTeamBot()
	team.Seal()
	data, err := json.Marshal(team)
	if err != nil {
		t.Fatal(err)
	}
	var decoded TeamBot
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if decoded.Revision() != team.Revision() {
		t.Fatalf("decoded revision = %d, want %d", decoded.Revision(), team.Revision())
	}
	if err := decoded.Validate(); err != nil {
		t.Fatalf("decoded sealed team bot rejected: %v", err)
	}

	decoded.Name = "Tampered"
	if err := decoded.Validate(); !HasCode(err, CodeHashMismatch) {
		t.Fatalf("tampered team bot: %v", err)
	}

	if err := decoded.UnmarshalJSON([]byte("not json")); !HasCode(err, CodeInvalidJSON) {
		t.Fatalf("invalid json: %v", err)
	}
}

func TestTeamBotRevisionMustPairWithHash(t *testing.T) {
	team := validTeamBot()
	team.Seal()
	team.storedHash = ""
	if err := team.Validate(); !HasCode(err, CodeRevisionInconsistent) {
		t.Fatalf("revision without hash: %v", err)
	}
	team.storedHash = team.Hash()
	team.revision = 0
	if err := team.Validate(); !HasCode(err, CodeRevisionInconsistent) {
		t.Fatalf("hash without revision: %v", err)
	}
}
