package main

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	randv2 "math/rand/v2"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type seat struct {
	id    string
	token string
	name  string
	role  string
}

type room struct {
	code       string
	players    []seat
	lastActive time.Time
	phase      string
	step       int
	revision   int
	round      int
	leader     int
	clueID     string
	flares     int
	rejections int
	successes  int
	failures   int
	team       []string
	route      string
	votes      map[string]string
	history    []any
	winner     string
}

type action struct {
	Type     string   `json:"type"`
	Step     int      `json:"step"`
	Team     []string `json:"team"`
	Route    string   `json:"route"`
	Vote     string   `json:"vote"`
	PlayerID string   `json:"playerId"`
}

type playerView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role,omitempty"`
}

type seatView struct {
	ID       string   `json:"id"`
	Role     string   `json:"role"`
	KnownIDs []string `json:"knownIds"`
	Voted    bool     `json:"voted"`
}

type roomView struct {
	Code       string       `json:"code"`
	HostID     string       `json:"hostId"`
	Players    []playerView `json:"players"`
	You        seatView     `json:"you"`
	Phase      string       `json:"phase"`
	Step       int          `json:"step"`
	Revision   int          `json:"revision"`
	Round      int          `json:"round"`
	LeaderID   string       `json:"leaderId"`
	BaseSize   int          `json:"baseSize"`
	Flares     int          `json:"flares"`
	Rejections int          `json:"rejections"`
	Successes  int          `json:"successes"`
	Failures   int          `json:"failures"`
	Team       []string     `json:"team"`
	Route      string       `json:"route"`
	VotedCount int          `json:"votedCount"`
	History    []any        `json:"history"`
	Winner     string       `json:"winner"`
}

type approvalView struct {
	Kind     string   `json:"kind"`
	Round    int      `json:"round"`
	LeaderID string   `json:"leaderId"`
	Team     []string `json:"team"`
	Route    string   `json:"route"`
	Approved bool     `json:"approved"`
	YesIDs   []string `json:"yesIds"`
	NoIDs    []string `json:"noIds"`
}

type missionView struct {
	Kind     string   `json:"kind"`
	Round    int      `json:"round"`
	Team     []string `json:"team"`
	Route    string   `json:"route"`
	Success  bool     `json:"success"`
	JamCount int      `json:"jamCount"`
	Forced   bool     `json:"forced"`
}

func newRoom(code string, now time.Time) *room {
	return &room{code: code, lastActive: now, phase: "lobby", step: 1, votes: make(map[string]string)}
}

func (r *room) addPlayer(name string) (token string, id string, err error) {
	name = strings.TrimSpace(name)
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 20 || strings.ContainsFunc(name, func(ch rune) bool {
		return unicode.IsControl(ch) || unicode.Is(unicode.Bidi_Control, ch)
	}) {
		return "", "", errors.New("请输入 1–20 个字符的有效昵称")
	}
	if r.phase != "lobby" {
		return "", "", errors.New("本局已开始，请等待返回大厅")
	}
	if len(r.players) >= 10 {
		return "", "", errors.New("房间已满")
	}
	for _, player := range r.players {
		if strings.EqualFold(player.name, name) {
			return "", "", errors.New("这个昵称已被使用")
		}
	}
	var random [44]byte
	_, _ = rand.Read(random[:])
	token = base64.RawURLEncoding.EncodeToString(random[:32])
	id = base64.RawURLEncoding.EncodeToString(random[32:])
	r.players = append(r.players, seat{id: id, token: token, name: name})
	r.revision++
	return token, id, nil
}

func (r *room) playerForToken(token string) string {
	for _, player := range r.players {
		if player.token == token {
			return player.id
		}
	}
	return ""
}

func (r *room) playerIndex(id string) int {
	return slices.IndexFunc(r.players, func(player seat) bool { return player.id == id })
}

func (r *room) baseSize() int {
	if r.round == 0 {
		return 0
	}
	if len(r.players) <= 6 {
		return [...]int{2, 2, 3, 3, 3}[r.round-1]
	}
	return [...]int{2, 3, 3, 4, 4}[r.round-1]
}

func (r *room) snapshot(id string) roomView {
	view := roomView{
		Code: r.code, Phase: r.phase, Step: r.step, Revision: r.revision,
		Round: r.round, BaseSize: r.baseSize(), Flares: r.flares, Rejections: r.rejections,
		Successes: r.successes, Failures: r.failures, Winner: r.winner, Route: r.route,
		Players: make([]playerView, 0, len(r.players)), VotedCount: len(r.votes),
		Team: append([]string{}, r.team...), History: append([]any{}, r.history...),
		You: seatView{ID: id, KnownIDs: []string{}},
	}
	if len(r.players) > 0 {
		view.HostID = r.players[0].id
		if r.round > 0 {
			view.LeaderID = r.players[r.leader].id
		}
	}
	if index := r.playerIndex(id); index >= 0 {
		view.You.Role = r.players[index].role
		_, view.You.Voted = r.votes[id]
	}
	for _, player := range r.players {
		public := playerView{ID: player.id, Name: player.name}
		if r.phase == "finished" {
			public.Role = player.role
		}
		view.Players = append(view.Players, public)
		if view.You.Role == "infiltrator" && player.role == "infiltrator" && player.id != id {
			view.You.KnownIDs = append(view.You.KnownIDs, player.id)
		}
	}
	if view.You.Role == "listener" {
		view.You.KnownIDs = append(view.You.KnownIDs, r.clueID)
	}
	return view
}

func (r *room) apply(id string, cmd action) error {
	index := r.playerIndex(id)
	if index < 0 {
		return errors.New("该席位已失效")
	}
	if cmd.Step != r.step {
		return errors.New("对局已进入下一阶段，请按最新状态操作")
	}
	var err error
	switch cmd.Type {
	case "start":
		if index != 0 || r.phase != "lobby" || len(r.players) < 5 {
			return errors.New("大厅至少需要 5 名玩家，由房主开局")
		}
		r.start()
	case "propose":
		err = r.propose(index, cmd.Team, cmd.Route)
	case "approve":
		err = r.approve(id, cmd.Vote)
	case "mission":
		err = r.mission(index, cmd.Vote)
	case "leave", "remove":
		if r.phase != "lobby" {
			return errors.New("请在大厅调整席位")
		}
		target := index
		if cmd.Type == "remove" {
			target = r.playerIndex(cmd.PlayerID)
			if index != 0 || target <= 0 {
				return errors.New("只有房主可以移除其他玩家的席位")
			}
		}
		r.players = slices.Delete(r.players, target, target+1)
	case "reset", "abort":
		if index != 0 || r.phase == "lobby" || (cmd.Type == "reset") != (r.phase == "finished") {
			return errors.New("只有房主可以在当前阶段结束本局")
		}
		r.reset()
	default:
		return errors.New("无法识别此操作")
	}
	if err == nil {
		r.revision++
	}
	return err
}

func (r *room) transition(phase string) {
	r.phase = phase
	r.step++
	clear(r.votes)
}

func (r *room) start() {
	var seed [32]byte
	_, _ = rand.Read(seed[:])
	random := randv2.New(randv2.NewChaCha8(seed))
	order := make([]int, len(r.players))
	for index := range r.players {
		order[index] = index
		r.players[index].role = "keeper"
	}
	random.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
	infiltrators := 2
	if len(order) >= 7 {
		infiltrators = 3
	}
	if len(order) == 10 {
		infiltrators = 4
	}
	for _, index := range order[:infiltrators] {
		r.players[index].role = "infiltrator"
	}
	r.players[order[infiltrators]].role = "listener"
	r.clueID = r.players[order[infiltrators+1]].id
	r.round = 1
	r.leader = random.IntN(len(order))
	r.flares = 2
	r.transition("propose")
}

func (r *room) reset() {
	for index := range r.players {
		r.players[index].role = ""
	}
	r.round, r.leader, r.flares, r.rejections, r.successes, r.failures = 0, 0, 0, 0, 0, 0
	r.clueID, r.route, r.winner = "", "", ""
	r.team, r.history = nil, nil
	r.transition("lobby")
}

func (r *room) propose(index int, team []string, route string) error {
	if r.phase != "propose" || index != r.leader {
		return errors.New("当前只有船长可以提交队伍")
	}
	size := r.baseSize()
	switch route {
	case "guarded":
		if r.flares == 0 {
			return errors.New("本局信标已用完")
		}
		size++
	case "direct":
	default:
		return errors.New("请选择有效航线")
	}
	if len(team) != size {
		return errors.New("队伍人数不符合所选航线")
	}
	for index, id := range team {
		if r.playerIndex(id) < 0 || slices.Contains(team[:index], id) {
			return errors.New("队伍需要选择不同的房间成员")
		}
	}
	r.team, r.route = slices.Clone(team), route
	r.transition("approval")
	return nil
}

func (r *room) approve(id string, vote string) error {
	if r.phase != "approval" || (vote != "yes" && vote != "no") || r.votes[id] != "" {
		return errors.New("当前无法提交这张组队票")
	}
	r.votes[id] = vote
	if len(r.votes) != len(r.players) {
		return nil
	}
	result := approvalView{
		Kind: "approval", Round: r.round, LeaderID: r.players[r.leader].id,
		Team: r.team, Route: r.route, YesIDs: []string{}, NoIDs: []string{},
	}
	for _, player := range r.players {
		if r.votes[player.id] == "yes" {
			result.YesIDs = append(result.YesIDs, player.id)
		} else {
			result.NoIDs = append(result.NoIDs, player.id)
		}
	}
	result.Approved = len(result.YesIDs) > len(r.players)/2
	r.history = append(r.history, result)
	if result.Approved {
		if r.route == "guarded" {
			r.flares--
		}
		r.transition("mission")
		return nil
	}
	r.rejections++
	r.team, r.route = nil, ""
	if r.rejections == 3 {
		r.finishMission(false, true, 0)
	} else {
		r.nextCaptain()
	}
	return nil
}

func (r *room) mission(index int, vote string) error {
	player := r.players[index]
	if r.phase != "mission" || !slices.Contains(r.team, player.id) || r.votes[player.id] != "" {
		return errors.New("当前无法提交这张任务票")
	}
	if vote != "pass" && (vote != "jam" || player.role != "infiltrator") {
		return errors.New("你的身份无法提交这张任务票")
	}
	r.votes[player.id] = vote
	if len(r.votes) == len(r.team) {
		jams := 0
		for _, ballot := range r.votes {
			if ballot == "jam" {
				jams++
			}
		}
		r.finishMission(jams == 0 || (r.route == "guarded" && jams == 1), false, jams)
	}
	return nil
}

func (r *room) finishMission(success bool, forced bool, jams int) {
	r.history = append(r.history, missionView{
		Kind: "mission", Round: r.round, Team: append([]string{}, r.team...), Route: r.route,
		Success: success, JamCount: jams, Forced: forced,
	})
	if success {
		r.successes++
	} else {
		r.failures++
	}
	r.rejections = 0
	if r.successes == 3 || r.failures == 3 {
		r.winner = "keepers"
		if r.failures == 3 {
			r.winner = "infiltrators"
		}
		r.transition("finished")
		return
	}
	r.round++
	r.team, r.route = nil, ""
	r.nextCaptain()
}

func (r *room) nextCaptain() {
	r.leader = (r.leader + 1) % len(r.players)
	r.transition("propose")
}
