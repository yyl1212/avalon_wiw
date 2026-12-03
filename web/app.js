"use strict";

const byId = (id) => document.getElementById(id);
const landing = byId("landing");
const roomPage = byId("room");
const phaseBody = byId("phase-body");
const phaseTitle = byId("phase-title");
const entryForm = byId("entry-form");
const entrySubmit = byId("entry-submit");
const joinCode = byId("join-code");
const seatKey = "fog-harbor.seat";
const codePattern = /^[A-Z0-9]{6}$/;
const roles = {
  keeper: { name: "守航者", detail: "守住雾港。让船队完成三次任务。" },
  listener: { name: "灯语员", detail: "守住雾港。你识得一位可靠的守航者。" },
  infiltrator: { name: "潜伏者", detail: "让三次任务失败。混入船队后，你可以秘密干扰。" },
};

let seat = null;
let room = null;
let mode = "create";
let acting = false;
let showingRole = false;
let route = "direct";
let selected = new Set();
let pollTimer = null;

function element(tag, className = "", text = "") {
  const node = document.createElement(tag);
  node.className = className;
  node.textContent = text;
  return node;
}

function button(text, className, id, onClick) {
  const node = element("button", className, text);
  node.type = "button";
  node.id = id;
  node.addEventListener("click", onClick);
  return node;
}

function message(id, text = "") {
  const node = byId(id);
  node.textContent = text;
  node.hidden = !text;
}

function urlForRoom(code) {
  const url = new URL(window.location.href);
  url.search = "";
  url.hash = "";
  if (code) url.searchParams.set("room", code);
  return url;
}

function readSeat() {
  try {
    const cached = JSON.parse(window.sessionStorage.getItem(seatKey));
    if (cached && codePattern.test(cached.code) && typeof cached.token === "string" && cached.token) return cached;
  } catch {
    // The game still works if the browser disables session storage.
  }
  return null;
}

function saveSeat(value) {
  try {
    if (value) window.sessionStorage.setItem(seatKey, JSON.stringify(value));
    else window.sessionStorage.removeItem(seatKey);
  } catch {
    // Keep the current seat in memory when browser storage is unavailable.
  }
}

async function request(path, { body, token } = {}) {
  const headers = { Accept: "application/json" };
  if (token) headers.Authorization = "Bearer " + token;
  if (body) headers["Content-Type"] = "application/json";
  let response;
  try {
    response = await fetch(new URL(path, document.baseURI), {
      method: body ? "POST" : "GET",
      headers,
      body: body ? JSON.stringify(body) : undefined,
      cache: "no-store",
      signal: AbortSignal.timeout?.(8000),
    });
  } catch {
    throw new Error("连接暂时中断，请稍后重试。");
  }
  if (response.status === 204) return null;
  const data = await response.json().catch(() => null);
  if (!response.ok || !data) {
    const error = new Error(data?.error || "服务暂时不可用，请稍后重试。");
    error.status = response.status;
    throw error;
  }
  return data;
}

function setMode(nextMode) {
  mode = nextMode;
  const joining = mode === "join";
  byId("create-mode").setAttribute("aria-pressed", String(!joining));
  byId("join-mode").setAttribute("aria-pressed", String(joining));
  byId("code-field").hidden = !joining;
  joinCode.required = joining;
  const arrow = element("span", "", "→");
  arrow.setAttribute("aria-hidden", "true");
  entrySubmit.replaceChildren(joining ? "加入房间 " : "创建房间 ", arrow);
  message("entry-error");
}

function goToLanding(error = "", code = "") {
  clearTimeout(pollTimer);
  saveSeat(null);
  room = null;
  seat = null;
  acting = false;
  showingRole = false;
  roomPage.hidden = true;
  landing.hidden = false;
  window.history.replaceState(null, "", urlForRoom(code));
  setMode(code ? "join" : "create");
  joinCode.value = code;
  message("entry-error", error);
  byId("nickname").focus();
}

function enterRoom(nextSeat, nextRoom) {
  clearTimeout(pollTimer);
  seat = nextSeat;
  saveSeat(seat);
  window.history.replaceState(null, "", urlForRoom(seat.code));
  landing.hidden = true;
  roomPage.hidden = false;
  message("connection-note");
  message("action-error");
  acceptRoom(nextRoom);
  byId("room-title").focus();
  schedulePoll();
}

function acceptRoom(nextRoom) {
  if (nextRoom.code !== seat?.code || (room && nextRoom.revision <= room.revision)) return;
  const newStep = nextRoom.step !== room?.step;
  const focusPhase = newStep && phaseBody.contains(document.activeElement);
  if (!room || room.phase === "lobby" || nextRoom.phase === "lobby") showingRole = false;
  if (newStep) {
    route = "direct";
    selected = new Set();
    message("action-error");
  }
  room = nextRoom;
  renderRoom();
  if (focusPhase) phaseTitle.focus({ preventScroll: true });
}

function schedulePoll() {
  clearTimeout(pollTimer);
  if (seat) pollTimer = setTimeout(pollRoom, document.hidden ? 3000 : 1100);
}

async function pollRoom() {
  const current = seat;
  if (!current) return;
  try {
    const data = await request("api/rooms/" + current.code, { token: current.token });
    if (seat !== current) return;
    message("connection-note");
    acceptRoom(data.room);
  } catch (error) {
    if (seat !== current) return;
    if (error.status === 401 || error.status === 404) {
      goToLanding("原席位已失效，请重新创建或加入房间。", current.code);
      return;
    }
    message("connection-note", "连接暂时中断，正在重连。");
  } finally {
    if (seat === current) schedulePoll();
  }
}

async function sendAction(type, extra = {}) {
  if (acting || !room || !seat) return;
  const current = seat;
  const step = room.step;
  acting = true;
  message("action-error");
  renderRoom();
  try {
    const data = await request("api/rooms/" + current.code + "/actions", {
      token: current.token,
      body: { type, step, ...extra },
    });
    if (seat !== current) return;
    if (type === "leave") goToLanding();
    else acceptRoom(data.room);
  } catch (error) {
    if (seat !== current) return;
    if (error.status === 401 || error.status === 404) {
      goToLanding("原席位已失效，请重新创建或加入房间。", current.code);
    } else {
      message("action-error", error.message);
    }
  } finally {
    acting = false;
    if (seat === current) renderRoom();
  }
}

function roomPlayerNames(ids) {
  return (ids || []).map((id) => room.players.find((player) => player.id === id)?.name).filter(Boolean).join("、") || "无";
}

function routeName(value) {
  return value === "guarded" ? "护航" : "直航";
}

function phase(label, title, description) {
  byId("phase-label").textContent = label;
  if (phaseTitle.textContent !== title) phaseTitle.textContent = title;
  phaseTitle.classList.toggle("winner-title", room.phase === "finished");
  byId("phase-description").textContent = description;
}

function commandButton(text, type, extra = {}, priority = "primary") {
  const control = button(text, priority + "-button", type + (extra.vote || ""), () => sendAction(type, extra));
  if (acting) control.setAttribute("aria-disabled", "true");
  return control;
}

function actions(...controls) {
  const group = element("div", "phase-actions");
  group.append(...controls);
  phaseBody.append(group);
}

function renderProposal() {
  const leader = room.leaderId === room.you.id;
  const rejections = room.rejections ? " 已连续否决 " + room.rejections + " 次。" : "";
  const round = "第 " + room.round + " 次任务";
  if (!leader) {
    phase(round, "等待船长提案", roomPlayerNames([room.leaderId]) + " 正在选择船员和航线。" + rejections);
    return;
  }
  phase(round, "点选出航船员", "选择航线和相应人数后，提交给全体船员表决。" + rejections);
  const routeOptions = element("div", "routes");
  for (const [choice, description] of [
    ["direct", room.baseSize + " 人 · 1 张干扰即失败"],
    ["guarded", (room.baseSize + 1) + " 人 · 消耗 1 个信标"],
  ]) {
    const control = button("", "route-option", "route-" + choice, () => {
      route = choice;
      if (route === "direct" && selected.size > room.baseSize) {
        selected = new Set(Array.from(selected).slice(0, room.baseSize));
      }
      renderRoom();
    });
    control.setAttribute("aria-pressed", String(route === choice));
    control.disabled = choice === "guarded" && !room.flares;
    control.append(element("strong", "", routeName(choice)), element("small", "", control.disabled ? "信标已用完" : description));
    routeOptions.append(control);
  }
  phaseBody.append(routeOptions);
  const required = room.baseSize + (route === "guarded" ? 1 : 0);
  phaseBody.append(element("p", "inline-note", "已选 " + selected.size + " / " + required + " 人"));
  const options = element("div", "team-selection");
  options.setAttribute("role", "group");
  options.setAttribute("aria-label", "出航船员");
  for (const player of room.players) {
    const checked = selected.has(player.id);
    const control = button(player.name, "", "select-" + player.id, () => {
      if (checked) selected.delete(player.id);
      else if (selected.size < required) selected.add(player.id);
      renderRoom();
    });
    control.setAttribute("aria-pressed", String(checked));
    options.append(control);
  }
  phaseBody.append(options);
  const submit = commandButton("提交提案", "propose", { team: Array.from(selected), route });
  submit.disabled = selected.size !== required;
  actions(submit);
}

function renderPhase() {
  phaseBody.replaceChildren();
  const host = room.hostId === room.you.id;
  const round = "第 " + room.round + " 次任务";
  switch (room.phase) {
    case "lobby": {
      const missing = Math.max(0, 5 - room.players.length);
      const description = missing ? "再邀请 " + missing + " 位船员即可开局。"
        : host ? "船员人数已足够。确认大家准备好后开始游戏。" : "船员人数已足够，等待房主开始。";
      phase("等待开局", "船员正在集结", description);
      if (host) {
        const start = commandButton("开始游戏", "start");
        start.disabled = missing > 0;
        actions(start);
      }
      break;
    }
    case "propose":
      renderProposal();
      break;
    case "approval":
      phase(round, "表决出航提案", "赞成票过半即可出航。表决结束后公开每位船员的赞否。");
      phaseBody.append(element("p", "crew-line credit-line", routeName(room.route) + "： " + roomPlayerNames(room.team)));
      phaseBody.append(element("p", "inline-note", "已表决 " + room.votedCount + " / " + room.players.length + " 人" + (room.you.voted ? " · 你已表决" : "")));
      if (!room.you.voted) {
        actions(commandButton("赞成", "approve", { vote: "yes" }), commandButton("否决", "approve", { vote: "no" }, "secondary"));
      }
      break;
    case "mission": {
      const inTeam = room.team.includes(room.you.id);
      const hint = inTeam ? "请秘密执行任务。结算时仅公开干扰票数。" : "你未随船出航，等待船队提交任务。";
      phase(round, "船队已出航", hint);
      phaseBody.append(element("p", "crew-line credit-line", routeName(room.route) + "： " + roomPlayerNames(room.team)));
      phaseBody.append(element("p", "inline-note", "已提交 " + room.votedCount + " / " + room.team.length + " 人" + (room.you.voted ? " · 你已提交" : "")));
      if (inTeam && !room.you.voted) {
        const pass = commandButton("执行任务", "mission", { vote: "pass" });
        if (room.you.role === "infiltrator") {
          const jam = commandButton("秘密干扰", "mission", { vote: "jam" }, "secondary");
          jam.classList.add("button-danger");
          actions(pass, jam);
        } else actions(pass);
      }
      break;
    }
    case "finished": {
      const success = room.winner === "keepers";
      phase("本局结算", success ? "守航方获胜" : "潜伏方获胜", success ? "三次守航成功，雾港迎来了黎明。" : "三次任务失败，潜伏者控制了航线。");
      if (host) actions(commandButton("返回大厅", "reset"));
      break;
    }
  }
}

function renderIdentity() {
  const role = roles[room.you.role];
  const panel = byId("identity-panel");
  const identity = byId("identity");
  panel.hidden = !role;
  identity.replaceChildren();
  if (!role) return;
  if (showingRole) {
    const card = element("div", "role-reveal role-" + room.you.role);
    card.append(element("strong", "", role.name), element("p", "", role.detail));
    const known = room.you.knownIds || [];
    if (known.length) {
      const label = room.you.role === "infiltrator" ? "同阵营潜伏者" : "可靠船员";
      card.append(element("p", "", label + "： " + roomPlayerNames(known)));
    }
    identity.append(card);
  }
  const toggle = button(showingRole ? "隐藏身份" : "查看身份", "secondary-button", "role-toggle", () => {
    showingRole = !showingRole;
    renderRoom();
  });
  toggle.setAttribute("aria-expanded", String(showingRole));
  identity.append(toggle);
}

function renderRoster() {
  const roster = byId("roster");
  const canRemove = room.phase === "lobby" && room.hostId === room.you.id;
  byId("roster-count").textContent = room.players.length + " / 10";
  roster.replaceChildren();
  for (const player of room.players) {
    const li = element("li");
    const tags = element("span", "roster-tags");
    li.append(element("span", "", player.name), tags);
    if (player.id === room.you.id) tags.append(element("span", "tag", "你"));
    if (player.id === room.hostId) tags.append(element("span", "tag", "房主"));
    if (player.id === room.leaderId && room.phase !== "finished" && room.phase !== "lobby") tags.append(element("span", "tag tag-captain", "船长"));
    if (room.team?.includes(player.id) && room.phase !== "finished") tags.append(element("span", "tag tag-team", "船队"));
    if (room.phase === "finished" && roles[player.role]) tags.append(element("span", "tag", roles[player.role].name));
    if (canRemove && player.id !== room.you.id) {
      const remove = button("移出", "quiet-button remove-seat", "remove-" + player.id, () => {
        if (!acting && window.confirm("将 " + player.name + " 移出房间？")) sendAction("remove", { playerId: player.id });
      });
      remove.setAttribute("aria-label", "移出 " + player.name);
      if (acting) remove.setAttribute("aria-disabled", "true");
      tags.append(remove);
    }
    roster.append(li);
  }
}

function renderHistory() {
  const history = room.history || [];
  const log = byId("history");
  const opened = new Set(Array.from(log.querySelectorAll("details[open]"), (item) => item.dataset.index));
  byId("log-panel").hidden = history.length === 0;
  log.replaceChildren();
  for (let index = history.length - 1; index >= 0; index--) {
    const item = history[index];
    const entry = element("details", "log-entry");
    entry.dataset.index = String(index);
    entry.open = opened.has(entry.dataset.index);
    const result = item.kind === "approval" ? item.approved : item.success;
    const round = "任务 " + item.round + " · ";
    let title;
    if (item.kind === "approval") {
      title = "船队提案" + (result ? "获批" : "被否决");
      entry.append(
        element("summary", "", round + title),
        element("p", "", roomPlayerNames([item.leaderId]) + " 提议" + routeName(item.route) + "： " + roomPlayerNames(item.team)),
        element("p", "", "赞成： " + roomPlayerNames(item.yesIds)),
        element("p", "", "否决： " + roomPlayerNames(item.noIds)),
      );
    } else {
      title = result ? "守航成功" : "任务失败";
      const description = item.forced ? "连续三次否决，未能出航。"
        : routeName(item.route) + " · 干扰 " + item.jamCount + " 票 · 船员 " + roomPlayerNames(item.team);
      entry.append(element("summary", result ? "result-success" : "result-failure", round + title), element("p", "", description));
    }
    entry.firstElementChild.id = "log-entry-" + index;
    log.append(entry);
  }
}

function renderRoom() {
  const activeId = document.activeElement?.id;
  const lobby = room.phase === "lobby";
  byId("room-title").textContent = lobby ? "船员集结" : room.phase === "finished" ? "航程结束" : "雾港航程";
  byId("room-code").textContent = room.code;
  byId("scoreboard").hidden = lobby;
  byId("success-count").textContent = room.successes;
  byId("failure-count").textContent = room.failures;
  byId("flare-count").textContent = room.flares;
  const exit = byId("exit-button");
  exit.hidden = !lobby && (room.phase === "finished" || room.hostId !== room.you.id);
  exit.textContent = lobby ? "离开房间" : "中止本局";
  exit.disabled = acting;
  exit.classList.toggle("button-danger", !lobby);
  phaseBody.setAttribute("aria-busy", String(acting));
  renderPhase();
  renderIdentity();
  renderRoster();
  renderHistory();
  if (activeId && document.activeElement === document.body) byId(activeId)?.focus({ preventScroll: true });
}

for (const value of ["create", "join"]) byId(value + "-mode").addEventListener("click", () => setMode(value));

entryForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  message("entry-error");
  const nickname = byId("nickname").value.trim();
  const code = joinCode.value.trim().toUpperCase();
  if (!nickname || Array.from(nickname).length > 20) {
    message("entry-error", "请输入 1–20 个字符的船员昵称。");
    return;
  }
  if (mode === "join" && !codePattern.test(code)) {
    message("entry-error", "请输入 6 位字母或数字组成的房间码。");
    return;
  }
  entrySubmit.disabled = true;
  try {
    const endpoint = mode === "create" ? "api/rooms" : "api/rooms/" + code + "/join";
    const data = await request(endpoint, { body: { name: nickname } });
    enterRoom({ code: data.room.code, token: data.token }, data.room);
  } catch (error) {
    message("entry-error", error.message);
  } finally {
    entrySubmit.disabled = false;
  }
});

byId("exit-button").addEventListener("click", () => {
  if (room.phase === "lobby") sendAction("leave");
  else if (window.confirm("中止本局并让所有船员返回大厅？")) sendAction("abort");
});

byId("rules-button").addEventListener("click", () => byId("rules-dialog").showModal());

byId("invite-button").addEventListener("click", () => {
  const input = byId("invite-url");
  input.value = urlForRoom(room.code).href;
  message("invite-status");
  byId("invite-dialog").showModal();
  input.select();
});

byId("copy-link").addEventListener("click", async () => {
  const input = byId("invite-url");
  try {
    if (navigator.clipboard) await navigator.clipboard.writeText(input.value);
    else {
      input.focus();
      input.select();
      if (!document.execCommand("copy")) throw new Error("Clipboard unavailable");
    }
    message("invite-status", "邀请链接已复制。");
  } catch {
    input.focus();
    input.select();
    message("invite-status", "请手动复制已选中的邀请链接。");
  }
});

async function restoreRoom() {
  const invite = (new URL(window.location.href).searchParams.get("room") || "").toUpperCase();
  if (invite) {
    setMode("join");
    joinCode.value = invite.slice(0, 6);
  }
  const cached = readSeat();
  if (!cached || (invite && cached.code !== invite)) return;
  entrySubmit.disabled = true;
  try {
    const data = await request("api/rooms/" + cached.code, { token: cached.token });
    enterRoom(cached, data.room);
  } catch (error) {
    if (error.status === 401 || error.status === 404) {
      goToLanding("原席位已失效，请重新创建或加入房间。", cached.code);
    } else message("entry-error", "暂时无法恢复席位，刷新页面可重试。");
  } finally {
    entrySubmit.disabled = false;
  }
}

restoreRoom();
