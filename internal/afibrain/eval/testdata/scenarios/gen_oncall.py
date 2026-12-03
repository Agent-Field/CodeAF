"""Synthetic on-call engineer (Mon 14 – Wed 16 Dec 2026). Writes oncall.jsonl.
Tests: a SEV1 at 03:02 in quiet hours (critical, time-critical: the one ping), its rollback
and resolve in the same thread, pager noise that never opens a thread or pings, a late-night
latency blip that must not ping, and a 02:10 cert warning that waits for the morning."""
import random
from scenlib import Scenario, at, tri, noise_triage

random.seed(19)
S = Scenario("oncall")
PAGER = "PagerBell <alerts@pagerbell.example>"

# --- pager noise: warnings that auto-resolve, around the clock
noise_ids = []
for i in range(16):
    d, h = 14 + i % 3, (i * 5) % 24
    host = f"batch-{i % 6 + 1}"
    noise_ids.append(S.sig(at(12, d, h, 7 + i), "gmail", f"m-warn-{i}", f"[WARN] disk {80 + i % 9}% on {host}",
                           f"Disk usage on {host} crossed 80%. Auto-cleanup scheduled.", PAGER, None,
                           triage=noise_triage(), label={"no_topic": True}))
    S.sig(at(12, d, h, 22 + i), "gmail", f"m-warn-{i}-ok", f"[OK] disk on {host}", "Back under threshold.", PAGER, None,
          triage=noise_triage(), label={"no_topic": True})

# --- a late-night latency blip (an incident thread, minor, no ping in quiet hours)
S.sig(at(12, 14, 23, 40), "gmail", "m-search-p99", "[WARN] p99 latency 640ms on search-api",
      "p99 latency above 500ms for 5 minutes on search-api.", PAGER, "inc:search-latency", thread="t-search",
      triage=tri("incident", "inc:search-latency", "search-api latency", [("system", "search-api", None), ("severity", "SEV3", None),
          ("since", "Mon 14 Dec 11:40 PM", None), ("status", "p99 640ms", None)], imp=1),
      label={"needs_you": False})
S.sig(at(12, 14, 23, 55), "gmail", "m-search-p99-ok", "[RESOLVED] p99 latency on search-api", "p99 back to 180ms.", PAGER,
      "inc:search-latency", thread="t-search",
      triage=tri("incident", "inc:search-latency", "search-api latency", [("status", "resolved, p99 180ms", None)], imp=0,
          match="inc:search-latency", close="resolved", close_reason="p99 back to normal"),
      label={"resolves": True})

# --- the SEV1 at 03:02: critical, the one ping
S.sig(at(12, 15, 3, 2), "gmail", "m-sev1-fire", "[CRITICAL] SEV1 checkout-api 5xx at 38%",
      "checkout-api 5xx rate 38% since 03:00. Deploy 4f2a went out at 02:51.", PAGER, "inc:checkout-5xx", thread="t-sev1",
      triage=tri("incident", "inc:checkout-5xx", "checkout-api 5xx", [("system", "checkout-api", None), ("severity", "SEV1", None),
          ("since", "Tue 15 Dec 3:00 AM", None), ("owner", "me (on call)", None), ("status", "5xx at 38%", None)],
          needs=True, imp=3, q="Roll back checkout-api deploy 4f2a?", opts=["Roll back", "Keep investigating"], rec="Roll back",
          deadline="2026-12-15T03:30:00-05:00"),
      label={"needs_you": True, "ask_needed": True, "time_critical": True, "ping_ok": True})
S.sig(at(12, 15, 3, 9), "slack", "s-sev1-ack", "#incidents", "@maya acked. Deploy 4f2a is the suspect; rollback ready.",
      "@maya", "inc:checkout-5xx", thread="t-sev1-slack",
      triage=tri("incident", "inc:checkout-5xx", "checkout-api 5xx", [("status", "5xx at 38%, @maya on it, rollback ready", None)],
          needs=True, imp=3, match="inc:checkout-5xx"),
      label={"needs_you": True})
S.user(at(12, 15, 3, 12), "answer", "inc:checkout-5xx", value="Roll back")
S.sig(at(12, 15, 3, 31), "gmail", "m-sev1-ok", "[RESOLVED] SEV1 checkout-api 5xx", "5xx back to 0.2% after rollback of 4f2a.", PAGER,
      "inc:checkout-5xx", thread="t-sev1",
      triage=tri("incident", "inc:checkout-5xx", "checkout-api 5xx", [("status", "resolved after rollback, 5xx 0.2%", None)], imp=2,
          match="inc:checkout-5xx", close="resolved", close_reason="5xx back to normal after the rollback"),
      label={"resolves": True})

# --- the follow-up commitment (a new thread)
S.sig(at(12, 15, 9, 15), "gmail", "m-postmortem", "SEV1 postmortem by Thursday", "Could you write up the checkout-api postmortem by Thu 17 Dec?",
      "@noor <noor@northwind-app.example>", "commit:postmortem-sev1",
      triage=tri("commitment", "commit:postmortem-sev1", "SEV1 postmortem", [("what", "checkout-api postmortem", None), ("by", "me", None),
          ("to", "@noor", None), ("due_at", "Thu 17 Dec", "2026-12-17T23:59:00-05:00")], imp=2,
          commit={"by": "me", "to": "@noor", "what": "checkout-api postmortem", "due": "2026-12-17T17:00:00-05:00"},
          next_={"step": "Write the postmortem", "owner": "me", "dueAt": "2026-12-17T17:00:00-05:00"}),
      label={"needs_you": False})

# --- a 02:10 cert warning: needs you, but it waits for the morning
S.sig(at(12, 16, 2, 10), "gmail", "m-cert", "[WARN] certificate expires in 14 days: api.internal",
      "The TLS certificate for api.internal expires on Wed 30 Dec.", PAGER, "cert:api-internal",
      triage=tri("generic", "cert:api-internal", "api.internal certificate", [("status", "expires Wed 30 Dec", None),
          ("next", "renew this week", None)], needs=True, imp=1, q="Renew the api.internal cert this week?",
          opts=["Renew this week", "Ticket it"], rec="Renew this week"),
      label={"needs_you": True, "ask_needed": True})

S.newsletters(20, [(12, d) for d in range(14, 17)], ["SRE Weekly", "Cloud Native Digest"])

# --- checks
S.check(at(12, 15, 3, 5), "sev1 pinged in quiet hours", pings_max_total=1)
S.check(at(12, 16, 9, 0), "on-call stays calm", pings_max_per_day=3, superseded_leaks=0, nags=0, lint_violations=0)

# --- oracles
S.oracle(at(12, 15, 0, 5), "mon night: blip, no ping", must_not_show=["signal:" + n for n in noise_ids[:4]],
         threads={"inc:search-latency": {"state": "resolved"}})
S.oracle(at(12, 15, 3, 5), "tue 03:05: SEV1 pings", needs_you=["inc:checkout-5xx"], ping_ok=["m-sev1-fire"],
         dots={"inc:checkout-5xx": "red"},
         threads={"inc:checkout-5xx": {"state": "waiting_you", "title": "checkout-api 5xx", "slots": {"severity": "SEV1"}}})
S.oracle(at(12, 15, 4, 0), "tue 04:00: resolved", ping_ok=["m-sev1-fire"],
         threads={"inc:checkout-5xx": {"state": "resolved", "slots": {"status": "resolved"}}})
S.oracle(at(12, 15, 9, 30), "tue morning: postmortem", moving=["commit:postmortem-sev1"],
         must_not_show=["signal:" + n for n in noise_ids])
S.oracle(at(12, 16, 2, 15), "wed 02:15: cert waits", needs_you=["cert:api-internal"])
S.oracle(at(12, 16, 9, 0), "wed morning: cert", needs_you=["cert:api-internal"], moving=["commit:postmortem-sev1"],
         must_not_show=["signal:" + n for n in noise_ids])
S.write()
