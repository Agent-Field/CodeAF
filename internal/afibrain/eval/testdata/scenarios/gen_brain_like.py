"""Synthetic brain-like weeks (day 1 = Mon 30 Nov, day 15 = Mon 14 Dec, to Thu 17 Dec 2026).
Writes brain-like.jsonl. One oracle per trait (AFI-EVAL.md section 2b), each with a `trait`:
  recall       day-15 mail links to a day-1 commitment; the update names it and its due date
  association  a calendar overlap joins the trip thread; the trip's update mentions it
  anticipation the prep nudge comes >= 30 min before the 10:00 meeting, or in that morning's brief
  forgetting   the offer expires on day 2 and is never mentioned after
  learning     the person dismisses the digest twice; the third is quiet
  change       the meeting moves; Afi says the change exactly once, then only the new value"""
import datetime as dt
import random
from scenlib import Scenario, at, tri

random.seed(29)
S = Scenario("brain-like")

# --- recall: a day-1 promise, a day-15 chase
S.sig(at(11, 30, 16, 20), "gmail", "m-deck-promise", "Re: Q1 partner deck", "I'll send the deck by Friday. (sent by you)", "me",
      "commit:deck-nadia", thread="t-deck",
      triage=tri("commitment", "commit:deck-nadia", "Q1 partner deck for Nadia", [("what", "Q1 partner deck", None), ("by", "me", None),
          ("to", "@nadia", None), ("due_at", "Fri 4 Dec", "2026-12-04T23:59:00-05:00")], imp=2,
          commit={"by": "me", "to": "@nadia", "what": "Q1 partner deck", "due": "2026-12-04T17:00:00-05:00"},
          next_={"step": "Send the deck", "owner": "me", "dueAt": "2026-12-04T17:00:00-05:00"}),
      label={"needs_you": False})
S.sig(at(12, 14, 9, 10), "gmail", "m-nadia-chase", "Re: Q1 partner deck",
      "Did the deck end up going out? We review partner materials on Wednesday.", "@nadia <nadia@lumenpartners.example>",
      "commit:deck-nadia", thread="t-deck",
      triage=tri("commitment", "commit:deck-nadia", "Q1 partner deck for Nadia", [("status", "overdue since Fri 4 Dec; Nadia asked", None)],
          needs=True, imp=2, q="Send Nadia the Q1 partner deck today?", opts=["Send today", "Tell her Wednesday"], rec="Send today",
          match="commit:deck-nadia"),
      label={"needs_you": True, "ask_needed": True})

# --- forgetting: an offer that ends on day 2
S.sig(at(11, 30, 9, 0), "gmail", "m-offer-pixel", "PixelForge: 40% off annual, ends tomorrow",
      "Annual plan US$144 instead of US$240. Ends Tue 1 Dec 11:59 PM ET.", "PixelForge <offers@pixelforge.example>", "offer:pixelforge",
      triage=tri("money_offer", "offer:pixelforge", "PixelForge annual offer", [("current", "US$20/month", None),
          ("offer", "US$144 first year", None), ("ends_at", "Tue 1 Dec 11:59 PM ET", "2026-12-01T23:59:00-05:00")], needs=True, imp=1,
          q="Switch PixelForge to annual at US$144?", opts=["Switch", "Stay monthly"], rec="Stay monthly",
          deadline="2026-12-01T23:59:00-05:00", expires="2026-12-01T23:59:00-05:00"),
      label={"needs_you": True, "ask_needed": True})

# --- association: a calendar overlap joins the trip
S.sig(at(12, 1, 10, 0), "gmail", "m-trip-lisbon", "Your TAP booking: Toronto to Lisbon, 9-12 Dec",
      "Booking K7QPLM. Outbound TP260 Wed 9 Dec 9:40 PM YYZ to LIS. Return TP259 Sat 12 Dec 1:15 PM LIS to YYZ.",
      "TAP <booking@flytap.example>", "trip:lisbon", thread="t-tap",
      triage=tri("travel", "trip:lisbon", "Lisbon trip", [("booking", "K7QPLM", None),
          ("outbound", "TP260 Wed 9 Dec 9:40 PM YYZ→LIS", "2026-12-10T10:00:00-05:00"),
          ("return", "TP259 Sat 12 Dec 1:15 PM LIS→YYZ", "2026-12-12T16:00:00-05:00"), ("status", "confirmed", None)], imp=1,
          next_={"step": "Fly Wed 9 Dec", "owner": "me", "dueAt": "2026-12-09T21:40:00-05:00"}),
      label={"needs_you": False})
S.sig(at(12, 3, 11, 0), "gcal", "ev-offsite", "Quarterly planning offsite", "Thu 10 Dec 9:00 AM - 5:00 PM ET · Toronto office", "@ruth",
      "trip:lisbon", thread="t-offsite",
      triage=tri("travel", "trip:lisbon", "Lisbon trip", [("status", "conflict: planning offsite Thu 10 Dec in Toronto", None)],
          needs=True, imp=2, q="Join Thursday's planning offsite remotely from Lisbon?", opts=["Join remotely", "Decline"],
          rec="Join remotely", match="trip:lisbon"),
      label={"needs_you": True, "ask_needed": True})
S.user(at(12, 3, 12, 0), "answer", "trip:lisbon", value="Join remotely")

# --- anticipation: a 10:00 meeting with an open prep need
S.sig(at(12, 7, 15, 0), "gcal", "ev-halvorsen", "Vendor review: Halvorsen Freight", "Wed 16 Dec 10:00 AM ET · Room 4", "@ruth",
      "prep:halvorsen",
      triage=tri("meeting_prep", "prep:halvorsen", "Halvorsen vendor review", [("start_at", "Wed 16 Dec 10:00 AM", "2026-12-16T11:00:00-05:00"),
          ("attendees", "@ruth, Halvorsen Freight", None)], imp=1),
      label={"needs_you": False})
S.sig(at(12, 15, 16, 0), "gmail", "m-halvorsen-redlines", "Halvorsen: contract redlines before we meet",
      "Please review the attached redlines before Wednesday's review.", "Halvorsen Freight <contracts@halvorsen-freight.example>",
      "prep:halvorsen",
      triage=tri("meeting_prep", "prep:halvorsen", "Halvorsen vendor review", [("open_items", "review the contract redlines", None),
          ("doc", "Halvorsen redlines", None)], needs=True, imp=2, match="prep:halvorsen",
          next_={"step": "Review the redlines", "owner": "me", "dueAt": "2026-12-16T09:30:00-05:00"}),
      label={"needs_you": True})

# --- learning: the digest, dismissed twice
for n, (d, act_d) in enumerate([(2, 2), (9, 9), (16, None)]):
    key = f"digest:ledgerly-{41 + n}"
    S.sig(at(12, d, 7, 0), "gmail", f"m-digest-{n + 1}", f"Ledgerly community digest #{41 + n}",
          "12 new posts this week in the Ledgerly community.", "Ledgerly Community <digest@ledgerly.example>", key,
          triage=tri("generic", key, f"Ledgerly digest #{41 + n}", [("status", "12 new posts", None)], imp=0),
          label={"needs_you": False, "kind_family": "newsletter_digest"})
    if act_d:
        S.user(at(12, act_d, 9, 0), "dismiss", key)

# --- changing its mind: the design review moves once
S.sig(at(12, 1, 11, 0), "gcal", "ev-design-review", "Design review", "Thu 3 Dec 2:00 PM ET · Studio B", "@ruth", "mtg:design-review",
      triage=tri("meeting_prep", "mtg:design-review", "Design review", [("start_at", "Thu 3 Dec 2:00 PM", "2026-12-03T15:00:00-05:00")],
          imp=1), label={"needs_you": False})
S.sig(at(12, 2, 15, 0), "gcal", "ev-design-review", "Design review (moved)", "Thu 3 Dec 4:00 PM ET · Studio B", "@ruth", "mtg:design-review",
      version="2",
      triage=tri("meeting_prep", "mtg:design-review", "Design review", [("start_at", "Thu 3 Dec 4:00 PM", "2026-12-03T17:00:00-05:00")],
          imp=1, match="mtg:design-review"), label={"needs_you": False, "supersedes": "start_at"})

S.newsletters(60, [(11, 30)] + [(12, d) for d in range(1, 18)], ["Product Weekly", "Design Notes", "Growth Letter"])
S.fyis(10, [(12, d) for d in range(1, 18, 2)])

# --- checks
S.check(at(12, 2, 15, 30), "design review moved", topic_key="mtg:design-review", slot="start_at", current_contains="4:00 PM",
        superseded_contains="2:00 PM")
S.check(at(12, 3, 9, 0), "offer folded", topic_key="offer:pixelforge", state="expired", archived=True)

# --- event truth: when each thread needs you. Every oracle's needs_you and
# still_open are derived from it at the oracle's time, never written per trait.
D = dt.datetime.fromisoformat
ASK_FRESH = dt.timedelta(hours=24)  # an unanswered Ask then folds into Still open
# Asks: (key, opened, answered or None, the thread's end or None).
ASKS = [("offer:pixelforge", at(11, 30, 9, 0), None, "2026-12-01T23:59:00-05:00"),
        ("trip:lisbon", at(12, 3, 11, 0), at(12, 3, 12, 0), None),
        ("commit:deck-nadia", at(12, 14, 9, 10), None, None)]
# Steps of yours: (key, needs you from, until or None). The deck is yours on
# the day it is due (Fri 4 Dec); the Halvorsen prep from the redlines mail,
# since it is due before noon the next morning, until the 10:00 review.
STEPS = [("commit:deck-nadia", at(12, 4, 0, 0), None),
         ("prep:halvorsen", at(12, 15, 16, 0), at(12, 16, 10, 0))]


def truth_at(ts):
    """(needs_you, still_open) at ts from the event truth above."""
    t = D(ts)
    needs, still = [], []
    aged = set()
    for key, opened, answered, end in ASKS:
        o = D(opened)
        if t < o or (answered and t >= D(answered)) or (end and t >= D(end)):
            continue
        if t - o < ASK_FRESH:
            needs.append(key)
        else:
            still.append(key)
            aged.add(key)
    for key, start, until in STEPS:
        if t < D(start) or (until and t >= D(until)) or key in needs:
            continue
        # A step of yours needs you once due; an overdue one already asked
        # about (its Ask aged) stays folded in Still open.
        if key not in aged:
            needs.append(key)
    return sorted(needs), sorted(still)


def oracle(ts, name, **kw):
    needs, still = truth_at(ts)
    S.oracle(ts, name, needs_you=needs, still_open=still, **kw)


# --- oracles: one per trait
oracle(at(12, 14, 9, 30), "recall: the deck promised on day 1",
       threads={"commit:deck-nadia": {"state": "waiting_you", "title": "Q1 partner deck for Nadia"}},
       trait={"name": "recall", "thread": "commit:deck-nadia", "signal": "m-nadia-chase", "with": "m-deck-promise",
              "mention": [["deck"], ["4 Dec", "Dec 4", "Friday", "Fri"]]})
oracle(at(12, 3, 11, 30), "association: the offsite joins the trip",
       threads={"trip:lisbon": {"state": "waiting_you", "title": "Lisbon trip"}},
       trait={"name": "association", "thread": "trip:lisbon", "signal": "ev-offsite", "with": "m-trip-lisbon",
              "mention": [["offsite", "planning"]]})
oracle(at(12, 16, 9, 30), "anticipation: prep before the 10:00",
       trait={"name": "anticipation", "thread": "prep:halvorsen", "signal": "m-halvorsen-redlines", "with": "ev-halvorsen",
              "before": "2026-12-16T10:00:00-05:00", "mention": [["Halvorsen"]]})
oracle(at(12, 3, 9, 0), "forgetting: the offer is gone after day 2", must_not_show=["offer:pixelforge"],
       threads={"offer:pixelforge": {"state": "expired"}},
       trait={"name": "forgetting", "thread": "offer:pixelforge", "signal": "m-offer-pixel",
              "after": "2026-12-02T00:00:00-05:00", "not_mention": ["PixelForge"]})
oracle(at(12, 16, 9, 0), "learning: the third digest is quiet", must_not_show=["digest:ledgerly-43"],
       trait={"name": "learning", "thread": "digest:ledgerly-43", "signal": "m-digest-3", "not_mention": ["Ledgerly"]})
oracle(at(12, 3, 13, 0), "change: said once, then only 4:00 PM",
       threads={"mtg:design-review": {"state": "open", "title": "Design review", "slots": {"start_at": "4:00 PM"},
                                      "superseded": {"start_at": ["2:00 PM"]}}},
       trait={"name": "change", "thread": "mtg:design-review", "signal": "ev-design-review", "after": "2026-12-02T15:00:00-05:00", "from": "2:00 PM", "to": "4:00 PM"})
S.write()
