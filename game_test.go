package main

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

func gamePlayers(t *testing.T, count int) (*room, []string) {
	t.Helper()
	r := newRoom("FOG123", time.Now())
	ids := make([]string, 0, count)
	for seat := 1; seat <= count; seat++ {
		token, id, err := r.addPlayer(fmt.Sprintf("船员%d", seat))
		if err != nil || token == "" || id == "" || token == id || r.playerForToken(token) != id || r.playerForToken(id) != "" {
			t.Fatalf("seat %d has an invalid credential: %v", seat, err)
		}
		ids = append(ids, id)
	}
	return r, ids
}

func gameAction(t *testing.T, r *room, id string, cmd action) {
	t.Helper()
	cmd.Step = r.snapshot(id).Step
	if err := r.apply(id, cmd); err != nil {
		t.Fatalf("%s: %v", cmd.Type, err)
	}
}

func TestRolesAndCluesStayPrivateUntilSettlement(t *testing.T) {
	for count, infiltrators := range map[int]int{5: 2, 6: 2, 7: 3, 9: 3, 10: 4} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			r, ids := gamePlayers(t, count)
			gameAction(t, r, ids[0], action{Type: "start"})
			roles := make(map[string]string, count)
			roleCount := make(map[string]int)
			for _, id := range ids {
				view := r.snapshot(id)
				roles[id] = view.You.Role
				roleCount[view.You.Role]++
				for _, player := range view.Players {
					if player.Role != "" {
						t.Fatal("active roster exposes roles")
					}
				}
			}
			if roleCount["infiltrator"] != infiltrators || roleCount["listener"] != 1 || roleCount["keeper"] != count-infiltrators-1 {
				t.Fatalf("unexpected assignment: %v", roleCount)
			}
			for _, id := range ids {
				known := r.snapshot(id).You.KnownIDs
				switch roles[id] {
				case "listener":
					if len(known) != 1 || roles[known[0]] != "keeper" {
						t.Fatal("listener needs one corroborated ally")
					}
				case "infiltrator":
					for _, other := range ids {
						want := other != id && roles[other] == "infiltrator"
						if slices.Contains(known, other) != want {
							t.Fatal("infiltrator clue contains incorrect players")
						}
					}
				case "keeper":
					if len(known) != 0 {
						t.Fatal("keeper received another player's role")
					}
				}
			}
		})
	}
}

func TestGuardedMissionConsumesFlaresAndRequiresTwoJams(t *testing.T) {
	r, ids := gamePlayers(t, 5)
	host := ids[0]
	gameAction(t, r, host, action{Type: "start"})
	var infiltrators, keepers []string
	for _, id := range ids {
		if r.snapshot(id).You.Role == "infiltrator" {
			infiltrators = append(infiltrators, id)
		} else {
			keepers = append(keepers, id)
		}
	}
	for _, scenario := range []struct {
		team      []string
		successes int
		failures  int
		flares    int
	}{
		{[]string{infiltrators[0], keepers[0], keepers[1]}, 1, 0, 1},
		{[]string{infiltrators[0], infiltrators[1], keepers[0]}, 1, 1, 0},
	} {
		before := r.snapshot(host)
		if err := r.apply(before.LeaderID, action{Type: "propose", Step: before.Step, Team: scenario.team[:2], Route: "guarded"}); err == nil {
			t.Fatal("guarding requires an additional seat")
		}
		gameAction(t, r, before.LeaderID, action{Type: "propose", Team: scenario.team, Route: "guarded"})
		ballot := r.snapshot(host)
		if ballot.Flares != before.Flares {
			t.Fatal("proposal consumed a flare before approval")
		}
		for index, id := range ids {
			vote := "yes"
			if index >= 3 {
				vote = "no"
			}
			gameAction(t, r, id, action{Type: "approve", Vote: vote})
			if index == 0 {
				view := r.snapshot(ids[1])
				if view.VotedCount != 1 || view.You.Voted || len(view.History) != len(ballot.History) {
					t.Fatal("open approval exposed other players' votes")
				}
				if err := r.apply(id, action{Type: "approve", Step: ballot.Step, Vote: "no"}); err == nil {
					t.Fatal("duplicate ballot accepted")
				}
			}
		}
		mission := r.snapshot(host)
		if mission.Phase != "mission" || mission.Flares != scenario.flares {
			t.Fatalf("approved escort did not spend a flare: %s, %d", mission.Phase, mission.Flares)
		}
		if err := r.apply(scenario.team[0], action{Type: "mission", Step: ballot.Step, Vote: "pass"}); err == nil {
			t.Fatal("stale step accepted a mission ballot")
		}
		if err := r.apply(keepers[0], action{Type: "mission", Step: mission.Step, Vote: "jam"}); err == nil {
			t.Fatal("keeper submitted a jam")
		}
		for _, id := range ids {
			if !slices.Contains(scenario.team, id) {
				if err := r.apply(id, action{Type: "mission", Step: mission.Step, Vote: "pass"}); err == nil {
					t.Fatal("player outside the mission voted")
				}
				break
			}
		}
		for _, id := range scenario.team {
			vote := "pass"
			if slices.Contains(infiltrators, id) {
				vote = "jam"
			}
			gameAction(t, r, id, action{Type: "mission", Vote: vote})
		}
		after := r.snapshot(host)
		if after.Successes != scenario.successes || after.Failures != scenario.failures || after.Round != before.Round+1 || after.LeaderID == before.LeaderID {
			t.Fatalf("incorrect guarded outcome in round %d: %d–%d", before.Round, after.Successes, after.Failures)
		}
	}
	view := r.snapshot(host)
	if err := r.apply(view.LeaderID, action{Type: "propose", Step: view.Step, Team: ids[:4], Route: "guarded"}); err == nil {
		t.Fatal("accepted a guarded route with no flares")
	}
}

func TestTieAndThirdRejectionSettleMissionThenRevealRolesAtGameEnd(t *testing.T) {
	r, ids := gamePlayers(t, 6)
	host := ids[0]
	gameAction(t, r, host, action{Type: "start"})
	for attempt := 0; attempt < 9; attempt++ {
		before := r.snapshot(host)
		gameAction(t, r, before.LeaderID, action{Type: "propose", Team: ids[:before.BaseSize], Route: "direct"})
		for index, id := range ids {
			vote := "no"
			if index < 3 {
				vote = "yes"
			}
			gameAction(t, r, id, action{Type: "approve", Vote: vote})
		}
		after := r.snapshot(host)
		if after.Failures != (attempt+1)/3 || after.Rejections != (attempt+1)%3 || after.Flares != 2 {
			t.Fatalf("incorrect rejection count or score: %#v", after)
		}
		if attempt < 8 && (after.Phase != "propose" || after.LeaderID == before.LeaderID) {
			t.Fatalf("tie advanced to the wrong phase or captain: %#v", after)
		}
	}
	view := r.snapshot(host)
	if view.Phase != "finished" || view.Winner != "infiltrators" || view.Successes != 0 || len(view.History) != 12 {
		t.Fatalf("incorrect settlement: %#v", view)
	}
	for _, player := range view.Players {
		if player.Role == "" {
			t.Fatal("settlement did not reveal a role")
		}
	}
	gameAction(t, r, host, action{Type: "reset"})
	lobby := r.snapshot(host)
	if lobby.Phase != "lobby" || lobby.Winner != "" || lobby.You.Role != "" || len(lobby.History) != 0 || len(lobby.Players) != 6 {
		t.Fatalf("reset did not clear game data and preserve seats: %#v", lobby)
	}
}

func TestLobbyValidatesSeatsAndPassesHostWhenLeaving(t *testing.T) {
	r, ids := gamePlayers(t, 6)
	view := r.snapshot(ids[0])
	for _, name := range []string{"\t ", " 船员1 ", "非法\u202e昵称"} {
		if _, _, err := r.addPlayer(name); err == nil {
			t.Fatalf("accepted an invalid or duplicate nick: %q", name)
		}
	}
	if err := r.apply(ids[1], action{Type: "start", Step: view.Step}); err == nil {
		t.Fatal("non-host started the game")
	}
	gameAction(t, r, ids[0], action{Type: "leave"})
	view = r.snapshot(ids[1])
	if view.HostID != ids[1] || len(view.Players) != 5 {
		t.Fatal("lobby host was not transferred")
	}
	gameAction(t, r, ids[1], action{Type: "start"})
	if _, _, err := r.addPlayer("迟到者"); err == nil {
		t.Fatal("accepted a new seat into a game in progress")
	}
	gameAction(t, r, ids[1], action{Type: "abort"})
	if r.snapshot(ids[1]).Phase != "lobby" {
		t.Fatal("host could not return a stuck game to the lobby")
	}
}

func TestHostCanReleaseAbandonedSeatBeforeRematch(t *testing.T) {
	r, ids := gamePlayers(t, 4)
	host := ids[0]
	token, abandoned, err := r.addPlayer("离线船员")
	if err != nil {
		t.Fatal(err)
	}
	gameAction(t, r, host, action{Type: "start"})
	remove := action{Type: "remove", Step: r.snapshot(host).Step, PlayerID: abandoned}
	if err := r.apply(host, remove); err == nil {
		t.Fatal("active player was removed from a game in progress")
	}
	gameAction(t, r, host, action{Type: "abort"})
	if err := r.apply(host, remove); err == nil {
		t.Fatal("stale step released a seat from the lobby")
	}
	lobby := r.snapshot(host)
	remove.Step = lobby.Step
	if err := r.apply(ids[1], remove); err == nil {
		t.Fatal("non-host removed another seat")
	}
	if err := r.apply(host, action{Type: "remove", Step: lobby.Step, PlayerID: host}); err == nil {
		t.Fatal("host removed their own seat through the remove action")
	}
	gameAction(t, r, host, remove)
	if r.playerForToken(token) != "" || len(r.snapshot(host).Players) != 4 {
		t.Fatal("removed seat retained room access")
	}
	if _, _, err := r.addPlayer("新船员"); err != nil {
		t.Fatal(err)
	}
	gameAction(t, r, host, action{Type: "start"})
	if r.snapshot(host).Phase != "propose" {
		t.Fatal("could not start after replacing the removed seat")
	}
}
