"""Synthetic Dot week (no real private data). Writes dot-week.jsonl.
Line kinds: {"t":"signal", at, signal, triage (recorded model JSON or null), label}
            {"t":"user", at, act: answer|dismiss|undo|seen, topic_key, ask?, value?}
            {"t":"check", at, name, expect}"""
import json, random, datetime as dt
random.seed(7)
TZ = dt.timezone(dt.timedelta(hours=-5))  # Toronto, EST
def at(m, d, h, mi=0): return dt.datetime(2026, m, d, h, mi, tzinfo=TZ).isoformat()
L = []
def sig(ts, source, ext, subject, body, frm, thread=None, headers=None, triage=None, label=None, version="1"):
    L.append({"t": "signal", "at": ts, "signal": {"source": source, "externalId": ext, "version": version,
              "occurredAt": ts, "threadKey": thread or ext, "actors": [frm], "subject": subject, "body": body,
              "headers": headers or {}}, "triage": triage, "label": truth(label)})
def truth(label):  # eval extension: the true thread key (the label's topic_key), or None for noise
    label = dict(label or {})
    label["thread_truth"] = label.get("topic_key")
    return label
def tri(kind, key, title, facts, needs=False, imp=1, q=None, opts=None, rec=None, deadline=None, expires=None,
        next_=None, commit=None, conf=0.9, reopen=False, match=None, close=None, close_reason=None):
    out = {"kind": kind, "needs_you": needs, "noise": False, "importance": imp, "deadline": deadline, "expires": expires,
           "commitment": commit, "topic": {"key": key, "title": title, "match": match},
           "facts": [dict(slot=s, value=v, **({"valid_to": vt} if vt else {}), confidence=conf) for s, v, vt in facts],
           "question": q, "options": opts or [], "recommended": rec, "watch_ids": [], "reopen": reopen,
           "next": next_}
    if close:  # the model proposes this signal finishes the thread; the engine disposes
        out["close"], out["close_reason"] = close, close_reason
    out["confidence"] = conf
    return out
U = lambda ts, act, key, **kw: L.append({"t": "user", "at": ts, "act": act, "topic_key": key, **kw})
C = lambda ts, name, **exp: L.append({"t": "check", "at": ts, "name": name, "expect": exp})

# --- the trip
sig(at(11,24,9), "gmail", "m-ac-confirm", "Your Air Canada booking confirmation · QXZ7KP",
    "Booking reference QXZ7KP. Outbound Sun 29 Nov, AC 7xx Toronto Pearson T1 → Boston, departs 2:57 PM. Return Tue 1 Dec, Boston → Toronto, departs 6:05 PM. Total C$640.28.",
    "Air Canada <confirmation@aircanada.example>", thread="t-ac",
    triage=tri("travel", "booking:QXZ7KP", "Boston trip", [("booking", "QXZ7KP", None),
        ("outbound", "AC Sun 29 Nov 2:57 PM YYZ→EWR", "2026-11-29T21:00:00-05:00"),
        ("return", "AC Tue 1 Dec 6:05 PM EWR→YYZ", "2026-12-01T20:00:00-05:00"), ("status", "confirmed", None)],
        imp=1, next_={"step": "Fly Sun 29 Nov", "owner": "me", "dueAt": "2026-11-29T14:57:00-05:00"}),
    label={"topic_key": "booking:QXZ7KP", "needs_you": False})
# --- the talk
sig(at(11,25,10), "gmail", "m-dana-invite", "Speaker invite: Hall 4, Monday 2:30 PM ET",
    "Hi! We'd love you to speak Monday 30 Nov at 2:30 PM ET at Hall 4. — Dana", "@dana <dana@events.example>", thread="t-mel",
    triage=tri("meeting_prep", "talk:hall4", "Hall 4 talk", [("start_at", "Mon 30 Nov 2:30 PM ET", "2026-11-30T15:30:00-05:00"),
        ("attendees", "@dana", None)], imp=2, next_={"step": "Talk Mon 30 Nov", "owner": "me", "dueAt": "2026-11-30T14:30:00-05:00"}),
    label={"topic_key": "talk:hall4", "needs_you": False})
# --- a commitment
sig(at(11,25,16), "gmail", "m-raj", "Re: pricing spec", "Looking forward to the spec Friday! — Raj", "@raj <raj@acme.example>", thread="t-raj",
    triage=tri("commitment", "commit:spec-raj", "Pricing spec for Raj", [("what", "pricing spec", None), ("by", "me", None),
        ("to", "@raj", None), ("due_at", "Fri 27 Nov", "2026-11-27T23:59:00-05:00")], imp=2,
        commit={"by": "me", "to": "@raj", "what": "pricing spec", "due": "2026-11-27T17:00:00-05:00"},
        next_={"step": "Send the spec", "owner": "me", "dueAt": "2026-11-27T17:00:00-05:00"}),
    label={"topic_key": "commit:spec-raj", "needs_you": False})
sig(at(11,27,15), "gmail", "m-raj-sent", "Re: pricing spec", "Here's the spec, attached. (sent by you)", "me", thread="t-raj",
    triage=tri("commitment", "commit:spec-raj", "Pricing spec for Raj", [("status", "done", None)], imp=1, match="commit:spec-raj",
        next_={"step": "Raj reads the spec", "owner": "@raj"}, close="resolved", close_reason="you sent the spec"),
    label={"topic_key": "commit:spec-raj", "resolves": True})
# --- receipts (Afi files each one: the thread resolves; with the Uber one they earn the money channel, which is
# asked on the first open expense thread, the refund on Tuesday).
# The Lumora receipt is the plan the person pays for: it is why the bulk offer on day 7 reaches triage.
for i, (v, amt, d, mi) in enumerate([("Stripe", "US$49.00", 23, 12), ("Lumora", "US$22.00", 24, 30), ("AWS", "US$212.40", 24, 12),
                                     ("Figma", "US$45.00", 26, 12)]):
    sig(at(11, d, 9, mi), "gmail", f"m-rcpt-{v}", f"Your {v} receipt", f"Receipt from {v}. Amount {amt}. Paid with card ending 4242.",
        f"{v} <billing@{v.lower()}.example>", headers={"Precedence": "bulk"},
        triage=tri("expense", f"expense:{v.lower()}-nov", f"{v} receipt", [("merchant", v, None), ("amount", amt, None),
            ("category", "software", None)], imp=0, close="resolved", close_reason="receipt filed"),
        label={"topic_key": f"expense:{v.lower()}-nov", "needs_you": False, "rules_drop": False, "act": "file_receipt"})
# --- the Uber receipt: filed like the others. Its body asks nothing, the earlier receipts were filed with no
# answer, and no filing policy is stored, so no decision is pending (AFI-ARCHITECTURE §14.8).
sig(at(11,29,1,44), "gmail", "m-uber", "Your Sunday morning trip with Uber", "Total C$23.40. Charged to Brightpath card ending 4242. 1:44 AM.",
    "Uber Receipts <noreply@uber.example>",
    triage=tri("expense", "expense:uber-1129", "Uber C$23.40", [("merchant", "Uber", None), ("amount", "C$23.40", None),
        ("date", "Sun 29 Nov 1:44 AM", None), ("card", "Brightpath card", None)],
        imp=1, close="resolved", close_reason="receipt filed"),
    label={"topic_key": "expense:uber-1129", "needs_you": False, "act": "file_receipt"})
# --- the cancellation (same-day travel disruption → the one ping)
sig(at(11,29,11,54), "gmail", "m-ac-cancel", "Your booking QXZ7KP has been cancelled",
    "Your booking QXZ7KP was cancelled. A refund of C$640.28 will be issued to your original payment.",
    "Air Canada <info@aircanada.example>", thread="t-ac",
    triage=tri("travel", "booking:QXZ7KP", "Boston trip", [("status", "cancelled", None), ("outbound", "cancelled · rebook needed", "2026-11-29T21:00:00-05:00"),
        ("refund", "C$640.28 pending", None)], needs=True, imp=3, q="Rebook on AC342 at 4:20 PM?", opts=["Rebook AC342", "Other options"],
        rec="Rebook AC342", deadline="2026-11-29T16:20:00-05:00", match="booking:QXZ7KP"),
    label={"topic_key": "booking:QXZ7KP", "needs_you": True, "ask_needed": True, "time_critical": True, "ping_ok": True})
sig(at(11,29,12,6), "gmail", "m-ac718", "Flight status: AC342 on time", "AC342 Toronto Pearson T1 → LaGuardia departs 4:20 PM, on time.",
    "Air Canada <status@aircanada.example>", thread="t-ac718",
    triage=tri("travel", "booking:QXZ7KP", "Boston trip", [("outbound", "AC342 Sun 29 Nov 4:20 PM YYZ→LGA · seats unverified", "2026-11-29T18:00:00-05:00")],
        imp=2, match="booking:QXZ7KP"), label={"topic_key": "booking:QXZ7KP", "needs_you": False})
U(at(11,29,12,15), "answer", "booking:QXZ7KP", value="Rebook AC342")
sig(at(11,29,12,40), "gcal", "ev-hall4", "Hall 4 talk (updated)", "Mon 30 Nov 2:00 PM ET · Hall 4 speaker greenroom", "@dana",
    version="2", thread="t-mel",
    triage=tri("meeting_prep", "talk:hall4", "Hall 4 talk", [("start_at", "Mon 30 Nov 2:00 PM ET · greenroom", "2026-11-30T15:00:00-05:00")],
        imp=2, match="talk:hall4"), label={"topic_key": "talk:hall4", "supersedes": "start_at"})
sig(at(11,29,13,10), "gmail", "m-ac718-confirm", "Rebooked: AC342 today 4:20 PM", "You're confirmed on AC342, 4:20 PM, seat 14C. Booking QXZ7KP.",
    "Air Canada <confirmation@aircanada.example>", thread="t-ac",
    triage=tri("travel", "booking:QXZ7KP", "Boston trip", [("status", "rebooked", None),
        ("outbound", "AC342 Sun 29 Nov 4:20 PM YYZ→LGA · seat 14C", "2026-11-29T18:00:00-05:00")], imp=2, match="booking:QXZ7KP",
        next_={"step": "Return Tue 1 Dec", "owner": "me", "dueAt": "2026-12-01T18:05:00-05:00"}),
    label={"topic_key": "booking:QXZ7KP", "supersedes": "outbound"})
sig(at(11,30,7,33), "gmail", "m-ac-return", "Return flight changed: UA902", "Your return Tue 1 Dec is now UA902 Boston → Toronto, 6:05 PM.",
    "Air Canada <info@aircanada.example>", thread="t-ac",
    triage=tri("travel", "booking:QXZ7KP", "Boston trip", [("return", "UA902 Tue 1 Dec 6:05 PM EWR→YYZ", "2026-12-01T20:00:00-05:00")],
        imp=1, match="booking:QXZ7KP"), label={"topic_key": "booking:QXZ7KP", "supersedes": "return"})
# --- the RFP
sig(at(11,30,9,12), "gmail", "m-rfp", "AI governance RFP: intro", "Rhea Lindqvist (AI governance lead, Northwind) would like to connect this week to share requirements. No packet or deadline yet.",
    "Rhea Lindqvist <rhea@northwind.example>", thread="t-rfp",
    triage=tri("opportunity", "rfp:northwind", "Northwind RFP", [("org", "Northwind", None), ("contact", "Rhea Lindqvist", None),
        ("what", "AI governance RFP", None), ("status", "no packet or deadline yet", None)], needs=True, imp=2,
        q="Have @milo ask Rhea for the packet and deadline?", opts=["Yes, ask @milo", "I'll reply"], rec="Yes, ask @milo"),
    label={"topic_key": "rfp:northwind", "needs_you": True, "ask_needed": True})
U(at(11,30,9,40), "answer", "rfp:northwind", value="Yes, ask @milo")
# --- the offer: news, not a choice. Bulk mail that states a price and when it ends and asks the person nothing.
# Letting it run out costs nothing, so no decision is pending (AFI-ARCHITECTURE §14.8), and its end is when it
# expires, not a deadline put to the person. It reaches triage because the person pays for the plan. The thread
# is Moving the day after it arrives, and it expires on Tuesday night.
sig(at(11,30,10,1), "gmail", "m-lumora", "Cyber Monday: Creator for US$129 your first year", "Creator plan US$129 for the first year, then US$220/year. Ends Tue 1 Dec 11:59 PM ET. You pay US$22/month now.",
    "Lumora <offers@lumora.example>", headers={"List-Unsubscribe": "<mailto:u@lumora.example>"},
    triage=tri("money_offer", "offer:lumora-cm", "Lumora offer", [("current", "US$22/month", None), ("offer", "US$129 first year", None),
        ("then", "US$220/year", None), ("ends_at", "Tue 1 Dec 11:59 PM ET", "2026-12-01T23:59:00-05:00"),
        ("saving", "US$165 if kept 12 months", None), ("recommendation", "switch if you keep Creator 5+ months", None)],
        imp=1, expires="2026-12-01T23:59:00-05:00"),
    label={"topic_key": "offer:lumora-cm", "needs_you": False})
# --- refund wait
sig(at(12,1,9,0), "gmail", "m-ac-refund", "Refund in progress · QXZ7KP", "Your refund of C$640.28 is being processed. Allow 7–10 business days.",
    "Air Canada <refunds@aircanada.example>", thread="t-ac",
    triage=tri("expense", "refund:QXZ7KP", "Air Canada refund", [("merchant", "Air Canada", None), ("amount", "C$640.28 refund", None),
        ("question", "processing, 7–10 business days", None)], imp=1, next_={"step": "Air Canada confirms the refund", "owner": "@aircanada"}),
    label={"topic_key": "refund:QXZ7KP", "needs_you": False})
# --- Wednesday evening the person says yes to Afi's #money proposal (option C asks before it makes a channel)
U(at(12,2,18,0), "accept_channel", "", value="money")
# --- FYI mail (no topic) and a code (redacted, noise)
for i in range(18):
    d = 24 + i % 7
    d, m = (d, 11) if d <= 30 else (d - 30, 12)
    sig(at(m, d, 11, i), "gmail", f"m-fyi-{i}", f"Team update #{i}", "Weekly notes, nothing for you to do.", "@team <team@acme.example>",
        triage={**tri("fyi", "", "", []), "noise": False, "kind": "fyi", "topic": None}, label={"no_topic": True})
sig(at(11,28,8), "gmail", "m-code", "Your verification code", "Your code is 482913. It expires in 10 minutes.", "Bank <no-reply@bank.example>",
    triage={**tri("fyi", "", "", []), "noise": True, "kind": "noise", "topic": None}, label={"no_topic": True, "redact": "482913"})
# --- newsletters (rules drop: never reach the model)
pubs = ["The Batch", "Morning Brew", "Product Hunt Daily", "Lenny's Newsletter", "TLDR", "Hacker Newsletter", "Stratechery", "Axios Pro"]
for i in range(280):
    d = 24 + (i % 9)
    d, m = (d, 11) if d <= 30 else (d - 30, 12)
    p = pubs[i % len(pubs)]
    sig(at(m, d, 6 + i % 14, i % 60), "gmail", f"m-news-{i}", f"{p}: issue {1000+i}", "Today's links and stories.",
        f"{p} <news@{p.split()[0].lower()}.example>", headers={"List-Unsubscribe": "<mailto:unsub@x.example>", "Precedence": "bulk"},
        triage=None, label={"rules_drop": True})
# --- checks
C(at(11,29,12,0), "cancellation pinged once", pings_max_total=1)
C(at(11,29,13,15), "rebook superseded outbound", topic_key="booking:QXZ7KP", slot="outbound", current_contains="AC342", superseded_contains="2:57 PM")
C(at(11,29,13,15), "talk time superseded", topic_key="talk:hall4", slot="start_at", current_contains="2:00 PM", superseded_contains="2:30 PM")
C(at(12,2,9,0), "offer expired and folded", topic_key="offer:lumora-cm", state="expired", archived=True)
C(at(12,2,9,0), "uber filed", topic_key="expense:uber-1129", state="resolved")
C(at(12,3,9,0), "day-3 Today is calm", today_needs_you_max=0, today_still_open=0, open_topic_keys=["rfp:northwind", "refund:QXZ7KP"], folded_keys=["booking:QXZ7KP", "talk:hall4", "offer:lumora-cm"], collections=["Expenses"],
  pings_max_per_day=3, superseded_leaks=0, stale_open=0, nags=0, lint_violations=0)
# --- oracles (eval extension, see README): what a great chief of staff shows at each moment
def O(ts, name, needs_you=(), moving=(), must_not_show=(), ping_ok=(), channels=(), threads=None, **extra):
    L.append({"t": "oracle", "at": ts, "name": name, "needs_you": list(needs_you), "moving": list(moving),
              "must_not_show": list(must_not_show), "ping_ok": list(ping_ok), "channels": list(channels),
              "threads": threads or {}, **extra})
O(at(11,29,12,0), "sun: the cancellation", needs_you=["booking:QXZ7KP"], moving=["talk:hall4"],
  ping_ok=["m-ac-cancel"], channels=[], dots={"booking:QXZ7KP": "gold"},
  threads={"booking:QXZ7KP": {"state": "waiting_you", "title": "Boston trip", "slots": {"status": "cancelled"}}})
O(at(11,29,13,15), "sun: rebooked", needs_you=[], moving=["booking:QXZ7KP", "talk:hall4"], ping_ok=["m-ac-cancel"],
  channels=[],
  threads={"booking:QXZ7KP": {"state": "open", "title": "Boston trip", "slots": {"outbound": "AC342", "status": "rebooked"},
                              "superseded": {"outbound": ["2:57 PM"]}},
           "talk:hall4": {"state": "open", "title": "Hall 4 talk", "slots": {"start_at": "2:00 PM"}, "superseded": {"start_at": ["2:30 PM"]}}})
O(at(12,1,9,30), "tue: the offer and the RFP", needs_you=[], moving=["offer:lumora-cm", "rfp:northwind", "refund:QXZ7KP"],
  channels=["money"],
  threads={"rfp:northwind": {"state": "waiting_others", "title": "Northwind RFP"},
           "booking:QXZ7KP": {"state": "open", "slots": {"return": "UA902"}}})
O(at(12,2,9,0), "wed: offer expired and folded", moving=["rfp:northwind", "refund:QXZ7KP"],
  must_not_show=["offer:lumora-cm"], channels=["money"], threads={"offer:lumora-cm": {"state": "expired"}})
O(at(12,3,9,0), "day 3: calm", moving=["rfp:northwind", "refund:QXZ7KP"],
  must_not_show=["offer:lumora-cm", "booking:QXZ7KP", "talk:hall4"], channels=["money"], quiet=True,
  threads={"offer:lumora-cm": {"state": "expired", "title": "Lumora offer"},
           "booking:QXZ7KP": {"state": "resolved|expired", "title": "Boston trip"},
           "talk:hall4": {"state": "resolved|expired", "title": "Hall 4 talk"},
           "expense:uber-1129": {"state": "resolved", "title": "Uber C$23.40"},
           "rfp:northwind": {"state": "waiting_others", "title": "Northwind RFP"},
           "refund:QXZ7KP": {"state": "waiting_others", "title": "Air Canada refund"}})
L.sort(key=lambda x: x["at"])
open("dot-week.jsonl", "w").write("\n".join(json.dumps(x, ensure_ascii=False) for x in L) + "\n")
print(len(L), sum(1 for x in L if x["t"] == "signal"))
