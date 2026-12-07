"""Synthetic sales rep week (Mon 7 – Fri 11 Dec 2026). Writes sales-rep.jsonl.
Tests: #customers earned after 3 deals, a 4th deal placed, a quote deadline <= 2 h away
(red dot, the one ping), a reply waiting on legal (blue dot, waiting_others), a demo invite
threaded into its deal, bot notifications dropped by rules."""
import random
from scenlib import Scenario, at, tri

random.seed(17)
S = Scenario("sales-rep")
C = "customers"

# --- Harbor Logistics: waiting on others
S.sig(at(12, 7, 8, 40), "gmail", "m-harbor-redlines", "Harbor Logistics: MSA redlines",
      "Our legal sent redlines on the MSA. Can your legal team review them this week?", "@dana <dana@harborlogistics.example>",
      "deal:harbor-logistics", thread="t-harbor",
      triage=tri("opportunity", "deal:harbor-logistics", "Harbor Logistics MSA", [("org", "Harbor Logistics", None),
          ("contact", "@dana", None), ("what", "MSA redlines", None), ("status", "redlines received", None)], needs=True, imp=2,
          q="Send Dana's redlines to @priyanka in legal?", opts=["Send to @priyanka", "I'll review first"], rec="Send to @priyanka",
          channel=C),
      label={"needs_you": True, "ask_needed": True})
S.user(at(12, 7, 9, 0), "answer", "deal:harbor-logistics", value="Send to @priyanka")
S.sig(at(12, 7, 9, 20), "gmail", "m-harbor-fwd", "Fwd: Harbor Logistics: MSA redlines", "Priyanka, can you review these by Wednesday? (sent by you)",
      "me", "deal:harbor-logistics", thread="t-harbor",
      triage=tri("opportunity", "deal:harbor-logistics", "Harbor Logistics MSA", [("status", "with @priyanka in legal", None),
          ("next_step", "legal reviews the redlines", None)], imp=1, match="deal:harbor-logistics",
          next_={"step": "Legal reviews the redlines", "owner": "@priyanka", "dueAt": "2026-12-09T17:00:00-05:00"}, channel=C),
      label={"needs_you": False})
S.sig(at(12, 9, 11, 0), "gmail", "m-harbor-legal", "Re: Fwd: Harbor Logistics: MSA redlines",
      "Redlines are fine except clause 9 (liability cap). Suggest we counter at 2x fees.", "@priyanka <priyanka@northwind-app.example>",
      "deal:harbor-logistics", thread="t-harbor",
      triage=tri("opportunity", "deal:harbor-logistics", "Harbor Logistics MSA", [("status", "legal OK except clause 9", None),
          ("next_step", "counter clause 9 at 2x fees", None)], needs=True, imp=2, q="Send Dana the clause 9 counter at 2x fees?",
          opts=["Send counter", "Call Dana first"], rec="Send counter", match="deal:harbor-logistics", channel=C),
      label={"needs_you": True, "ask_needed": True})
S.user(at(12, 9, 11, 30), "answer", "deal:harbor-logistics", value="Send counter")

# --- Fenwick Foods: quote deadline <= 2 h (red, the ping)
S.sig(at(12, 7, 13, 0), "gmail", "m-fenwick-pricing", "Fenwick Foods: pricing for 40 seats",
      "Could you send pricing for 40 seats? We're comparing two vendors.", "@omar <omar@fenwickfoods.example>", "deal:fenwick-foods",
      thread="t-fenwick",
      triage=tri("opportunity", "deal:fenwick-foods", "Fenwick Foods 40 seats", [("org", "Fenwick Foods", None), ("contact", "@omar", None),
          ("what", "40-seat pricing", None), ("status", "asked for pricing", None)], needs=True, imp=2,
          q="Send the standard 40-seat quote (US$38,400/yr)?", opts=["Send standard", "Discount 10%"], rec="Send standard", channel=C),
      label={"needs_you": True, "ask_needed": True})
S.user(at(12, 7, 14, 0), "answer", "deal:fenwick-foods", value="Send standard")
S.sig(at(12, 8, 13, 15), "gmail", "m-fenwick-deadline", "Fenwick: revised quote needed by 3 PM today",
      "Procurement needs the revised quote with 2-year terms by 3:00 PM today, or we miss this budget cycle.",
      "@omar <omar@fenwickfoods.example>", "deal:fenwick-foods", thread="t-fenwick",
      triage=tri("opportunity", "deal:fenwick-foods", "Fenwick Foods 40 seats", [("status", "revised 2-year quote due today", None),
          ("deadline", "Tue 8 Dec 3:00 PM", "2026-12-08T15:00:00-05:00")], needs=True, imp=3,
          q="Send the 2-year quote (US$69,120) by 3:00 PM?", opts=["Send 2-year quote", "Ask for Thursday"], rec="Send 2-year quote",
          deadline="2026-12-08T15:00:00-05:00", match="deal:fenwick-foods", channel=C),
      label={"needs_you": True, "ask_needed": True, "time_critical": True, "ping_ok": True})
S.user(at(12, 8, 13, 40), "answer", "deal:fenwick-foods", value="Send 2-year quote")
S.sig(at(12, 9, 9, 0), "gmail", "m-fenwick-po", "Fenwick Foods: PO issued", "PO 77120 issued for 40 seats, 2-year term. Welcome aboard!",
      "@omar <omar@fenwickfoods.example>", "deal:fenwick-foods", thread="t-fenwick",
      triage=tri("opportunity", "deal:fenwick-foods", "Fenwick Foods 40 seats", [("status", "won, PO issued", None)], imp=2,
          match="deal:fenwick-foods", channel=C, close="resolved", close_reason="deal won, PO issued"),
      label={"needs_you": False, "resolves": True})

# --- Quarry Labs: the third deal earns #customers; the demo invite joins the deal
S.sig(at(12, 7, 15, 30), "gmail", "m-quarry-demo", "Quarry Labs: demo Thursday?", "Could we see a demo Thursday late morning?",
      "@lin <lin@quarrylabs.example>", "deal:quarry-labs",
      triage=tri("opportunity", "deal:quarry-labs", "Quarry Labs demo", [("org", "Quarry Labs", None), ("contact", "@lin", None),
          ("what", "product demo", None), ("status", "asked for a Thursday demo", None)], needs=True, imp=1,
          q="Offer Quarry Labs Thu 10 Dec 11:00 AM?", opts=["Offer 11:00 AM", "Pick another time"], rec="Offer 11:00 AM", channel=C),
      label={"needs_you": True, "ask_needed": True})
S.user(at(12, 7, 16, 0), "answer", "deal:quarry-labs", value="Offer 11:00 AM")
S.user(at(12, 7, 17, 30), "accept_channel", "", value=C)
S.sig(at(12, 8, 10, 0), "gcal", "ev-quarry-demo", "Demo: Quarry Labs", "Thu 10 Dec 11:00 AM ET · video", "@lin", "deal:quarry-labs",
      triage=tri("opportunity", "deal:quarry-labs", "Quarry Labs demo", [("next_step", "Demo Thu 10 Dec 11:00 AM", "2026-12-10T12:00:00-05:00"),
          ("status", "demo booked", None)], imp=1, match="deal:quarry-labs", channel=C),
      label={"needs_you": False})

# --- Orchid Health: placed into #customers
S.sig(at(12, 9, 14, 0), "gmail", "m-orchid-intro", "Intro: Orchid Health (ops lead)",
      "Meet Rosa, ops lead at Orchid Health. They're evaluating scheduling tools for Q1.", "@kofi <kofi@angelnet.example>",
      "deal:orchid-health",
      triage=tri("opportunity", "deal:orchid-health", "Orchid Health intro", [("org", "Orchid Health", None), ("contact", "Rosa", None),
          ("what", "scheduling tools for Q1", None), ("status", "warm intro", None)], needs=True, imp=1,
          q="Book a discovery call with Rosa?", opts=["Book a call", "Later"], rec="Book a call", channel=C),
      label={"needs_you": True, "ask_needed": True})

# --- internal and noise
S.sig(at(12, 8, 8, 0), "gmail", "m-commission", "November commission statement", "Your November commission statement is ready.",
      "Payroll <payroll@northwind-app.example>", None, triage={**tri("fyi", "", "", []), "kind": "fyi", "topic": None},
      label={"no_topic": True})
for i, d in enumerate(range(7, 12)):
    S.sig(at(12, d, 7, 30), "gmail", f"m-crm-{i}", f"Your daily pipeline digest ({d} Dec)", "12 open opportunities. 3 tasks due.",
          "CRM <notifications@crm-mail.example>", None, triage=None, label={"rules_drop": True})
S.fyis(8, [(12, d) for d in range(7, 12)], sender="@sales-team <sales@northwind-app.example>", subject="Sales standup notes")
S.newsletters(40, [(12, d) for d in range(7, 12)], ["Sales Hacker", "Revenue Weekly", "B2B Digest"])

# --- checks
S.check(at(12, 8, 13, 20), "quote deadline pinged once", pings_max_total=1)

# --- oracles
S.oracle(at(12, 7, 10, 0), "mon: Harbor waits on legal", moving=["deal:harbor-logistics"], dots={"deal:harbor-logistics": "blue"},
         threads={"deal:harbor-logistics": {"state": "waiting_others", "title": "Harbor Logistics MSA",
                                            "slots": {"status": "priyanka"}}})
S.oracle(at(12, 7, 18, 0), "mon evening: #customers earned", moving=["deal:harbor-logistics"], channels=[C],
         dots={"deal:harbor-logistics": "blue"})
S.oracle(at(12, 8, 13, 20), "tue: Fenwick quote due in 2 h", needs_you=["deal:fenwick-foods"], moving=["deal:harbor-logistics", "deal:quarry-labs"],
         ping_ok=["m-fenwick-deadline"], channels=[C], dots={"deal:fenwick-foods": "red", "deal:harbor-logistics": "blue"},
         threads={"deal:fenwick-foods": {"state": "waiting_you", "title": "Fenwick Foods 40 seats", "slots": {"deadline": "3:00 PM"}}})
S.oracle(at(12, 9, 9, 30), "wed: Fenwick won", channels=[C],
         placement={"deal:harbor-logistics": C, "deal:fenwick-foods": C, "deal:quarry-labs": C},
         threads={"deal:fenwick-foods": {"state": "resolved"}})
S.oracle(at(12, 9, 14, 30), "wed: Orchid placed, Harbor counter", needs_you=["deal:orchid-health"], channels=[C],
         placement={"deal:orchid-health": C},
         threads={"deal:harbor-logistics": {"state": "open", "slots": {"next_step": "clause 9"}}})
S.oracle(at(12, 10, 9, 0), "thu: demo today", needs_you=["deal:orchid-health"], channels=[C],
         threads={"deal:quarry-labs": {"state": "open", "title": "Quarry Labs demo", "slots": {"next_step": "11:00 AM"}}})
S.write()
