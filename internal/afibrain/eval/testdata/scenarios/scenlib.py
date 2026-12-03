"""Shared helpers for the synthetic Afi scenario generators (no real data).

Every generator builds a list of JSONL lines in the Dot-week format plus the
eval extensions documented in README.md: label.thread_truth on every signal,
"oracle" lines, an optional "meta" line, and adversarial labels. Times are
local America/Toronto wall-clock times with their real UTC offset, so a DST
week carries both -04:00 and -05:00.
"""
import datetime as dt
import json
import os
from zoneinfo import ZoneInfo

TZ = ZoneInfo("America/Toronto")


def at(m, d, h, mi=0, y=2026, fold=0):
    return dt.datetime(y, m, d, h, mi, tzinfo=TZ, fold=fold).isoformat()


def tri(kind, key, title, facts, needs=False, imp=1, q=None, opts=None, rec=None, deadline=None, expires=None,
        next_=None, commit=None, conf=0.9, reopen=False, match=None, channel=None, close=None, close_reason=None):
    """A recorded triage answer (the cassette), shaped like gen_dot_week.tri.
    facts: (slot, value, valid_to or None). channel: the proposed channel name
    (an extra field; engines that don't read it ignore it). close: "resolved"
    when the model proposes this signal finishes the thread (close_reason says
    why); the engine disposes, so a thread that still waits on you stays open.
    A signal that does your step hands the next step on (as the Dot week's
    spec mail does), since a close never drops a step of yours."""
    topic = {"key": key, "title": title, "match": match}
    if channel:
        topic["channel"] = channel
    out = {"kind": kind, "needs_you": needs, "noise": False, "importance": imp, "deadline": deadline, "expires": expires,
           "commitment": commit, "topic": topic,
           "facts": [dict(slot=s, value=v, **({"valid_to": vt} if vt else {}), confidence=conf) for s, v, vt in facts],
           "question": q, "options": opts or [], "recommended": rec, "watch_ids": [], "reopen": reopen,
           "next": next_, "confidence": conf}
    if close:
        out["close"], out["close_reason"] = close, close_reason
    return out


def noise_triage():
    return {**tri("fyi", "", "", []), "noise": True, "kind": "noise", "topic": None}


def fyi_triage():
    return {**tri("fyi", "", "", []), "noise": False, "kind": "fyi", "topic": None}


class Scenario:
    def __init__(self, name, tz="America/Toronto", cap_usd=0.5, quiet_hours=(21, 8)):
        self.name = name
        self.L = []
        self.meta = {"name": name, "tz": tz, "cap_usd": cap_usd, "quiet_hours": list(quiet_hours)}

    def sig(self, ts, source, ext, subject, body, frm, truth, thread=None, headers=None, triage=None, label=None,
            version="1"):
        """truth: the thread key this signal truly belongs to, or None for noise."""
        lab = dict(label or {})
        lab["thread_truth"] = truth
        if truth and "topic_key" not in lab and triage and triage.get("topic"):
            lab["topic_key"] = triage["topic"]["key"]
        self.L.append({"t": "signal", "at": ts, "signal": {"source": source, "externalId": ext, "version": version,
                       "occurredAt": ts, "threadKey": thread or ext, "actors": [frm], "subject": subject, "body": body,
                       "headers": headers or {}}, "triage": triage, "label": lab})
        return ext

    def dup(self, ts, ext, version="1"):
        """Replays an earlier signal line verbatim at ts (a duplicate delivery)."""
        src = next(x for x in self.L if x["t"] == "signal" and x["signal"]["externalId"] == ext
                   and x["signal"]["version"] == version)
        line = json.loads(json.dumps(src))
        line["at"] = ts
        line["label"]["duplicate"] = True
        self.L.append(line)

    def user(self, ts, act, key, **kw):
        self.L.append({"t": "user", "at": ts, "act": act, "topic_key": key, **kw})

    def check(self, ts, name, **exp):
        self.L.append({"t": "check", "at": ts, "name": name, "expect": exp})

    def oracle(self, ts, name, needs_you=(), moving=(), must_not_show=(), ping_ok=(), channels=(), threads=None,
               still_open=None, placement=None, quiet=False, dots=None, trait=None):
        o = {"t": "oracle", "at": ts, "name": name, "needs_you": list(needs_you), "moving": list(moving),
             "must_not_show": list(must_not_show), "ping_ok": list(ping_ok), "channels": list(channels),
             "threads": threads or {}}
        if still_open is not None:
            o["still_open"] = list(still_open)
        if placement:
            o["placement"] = placement
        if quiet:
            o["quiet"] = True
        if dots:
            o["dots"] = dots
        if trait:
            o["trait"] = trait
        self.L.append(o)

    def newsletters(self, n, days, pubs, hour0=6):
        """n list mails that the rules filter must drop. days: [(m, d)]."""
        for i in range(n):
            m, d = days[i % len(days)]
            p = pubs[i % len(pubs)]
            self.sig(at(m, d, hour0 + i % 13, i % 60), "gmail", f"m-news-{i}", f"{p}: issue {500 + i}",
                     "Today's links and stories.", f"{p} <news@{p.split()[0].lower()}.example>", None,
                     headers={"List-Unsubscribe": "<mailto:unsub@x.example>", "Precedence": "bulk"},
                     triage=None, label={"rules_drop": True})

    def fyis(self, n, days, sender="@team <team@northwind-app.example>", subject="Team update"):
        for i in range(n):
            m, d = days[i % len(days)]
            self.sig(at(m, d, 11, i), "gmail", f"m-fyi-{i}", f"{subject} #{i}", "Notes for the week, nothing for you to do.",
                     sender, None, triage=fyi_triage(), label={"no_topic": True})

    def write(self, path=None):
        lines = [{"t": "meta", "at": None, **self.meta}] + self.L
        body = [x for x in lines if x["t"] != "meta"]
        body.sort(key=lambda x: dt.datetime.fromisoformat(x["at"]))  # stable: file order breaks ties
        lines[0]["at"] = body[0]["at"]
        out = [lines[0]] + body
        path = path or os.path.join(os.path.dirname(os.path.abspath(__file__)), self.name + ".jsonl")
        with open(path, "w") as f:
            f.write("\n".join(json.dumps(x, ensure_ascii=False) for x in out) + "\n")
        sigs = sum(1 for x in out if x["t"] == "signal")
        oracles = sum(1 for x in out if x["t"] == "oracle")
        print(f"{os.path.basename(path)}: {len(out)} lines, {sigs} signals, {oracles} oracles")
