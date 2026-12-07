"""Synthetic founder hiring week (Mon 7 – Sun 13 Dec 2026). Writes founder-hiring.jsonl.
Tests: #hiring earned after 3 candidate threads, candidates threaded (calendar invites land
in the candidate's thread), an interview moved twice (supersession), a 4th candidate placed."""
import random
from scenlib import Scenario, at, tri

random.seed(11)
S = Scenario("founder-hiring")
HIRING = "hiring"
MARA = "Mara Lindqvist <mara@talentloop.example>"

# --- candidate 1: Priya, interview moved twice
S.sig(at(12, 7, 9, 5), "gmail", "m-priya-intro", "Intro: Priya Nandakumar, staff engineer",
      "Priya led payments infrastructure at a fintech for six years. She can interview this week. Want me to set up a first call?",
      MARA, "cand:priya-n", thread="t-priya",
      triage=tri("generic", "cand:priya-n", "Priya N., staff engineer", [("status", "intro from recruiter", None),
          ("next", "first call to schedule", None)], needs=True, imp=2, q="Set up a first call with Priya?",
          opts=["Yes, Tue afternoon", "Pass"], rec="Yes, Tue afternoon", channel=HIRING),
      label={"needs_you": True, "ask_needed": True})
S.user(at(12, 7, 9, 30), "answer", "cand:priya-n", value="Yes, Tue afternoon")
S.sig(at(12, 7, 17, 10), "gcal", "ev-int-priya", "Interview: Priya Nandakumar", "Tue 8 Dec 2:00 PM ET · video call", "@mara",
      "cand:priya-n", thread="t-ev-priya",
      triage=tri("generic", "cand:priya-n", "Priya N., staff engineer", [("status", "interview scheduled", None),
          ("next", "Interview Tue 8 Dec 2:00 PM", "2026-12-08T15:00:00-05:00")], imp=2, match="cand:priya-n", channel=HIRING),
      label={"needs_you": False})
S.sig(at(12, 8, 9, 58), "gmail", "m-priya-move", "Re: Intro: Priya Nandakumar, staff engineer",
      "Priya has a conflict today. She asked to move to Wednesday 11:00 AM; I've updated the invite.", MARA, "cand:priya-n",
      thread="t-priya",
      triage=tri("generic", "cand:priya-n", "Priya N., staff engineer", [("next", "Interview Wed 9 Dec 11:00 AM", "2026-12-09T12:00:00-05:00")],
          imp=2, match="cand:priya-n", channel=HIRING),
      label={"needs_you": False, "supersedes": "next"})
S.sig(at(12, 8, 10, 5), "gcal", "ev-int-priya", "Interview: Priya Nandakumar (moved)", "Wed 9 Dec 11:00 AM ET · video call", "@mara",
      "cand:priya-n", thread="t-ev-priya", version="2",
      triage=tri("generic", "cand:priya-n", "Priya N., staff engineer", [("next", "Interview Wed 9 Dec 11:00 AM", "2026-12-09T12:00:00-05:00")],
          imp=2, match="cand:priya-n", channel=HIRING),
      label={"needs_you": False, "supersedes": "next"})
S.sig(at(12, 9, 8, 40), "gcal", "ev-int-priya", "Interview: Priya Nandakumar (moved again)", "Wed 9 Dec 3:30 PM ET · video call", "@mara",
      "cand:priya-n", thread="t-ev-priya", version="3",
      triage=tri("generic", "cand:priya-n", "Priya N., staff engineer", [("next", "Interview Wed 9 Dec 3:30 PM", "2026-12-09T16:30:00-05:00")],
          imp=2, match="cand:priya-n", channel=HIRING),
      label={"needs_you": False, "supersedes": "next"})
S.sig(at(12, 9, 17, 0), "gmail", "m-priya-debrief", "Priya: debrief notes", "Panel says strong yes. Next step is references.",
      "@jun <jun@northwind-app.example>", "cand:priya-n", thread="t-priya-debrief",
      triage=tri("generic", "cand:priya-n", "Priya N., staff engineer", [("status", "panel strong yes", None),
          ("next", "check references", None)], needs=True, imp=2, q="Start Priya's reference checks?",
          opts=["Start references", "Wait"], rec="Start references", match="cand:priya-n", channel=HIRING),
      label={"needs_you": True, "ask_needed": True})
S.user(at(12, 9, 17, 30), "answer", "cand:priya-n", value="Start references")

# --- candidate 2: Tomás
S.sig(at(12, 7, 11, 20), "gmail", "m-tomas-apply", "Application: Tomás Varga, product designer",
      "Tomás Varga applied for Product Designer. Portfolio attached; screening questions answered.",
      "Careers form <careers@northwind-app.example>", "cand:tomas-v",
      triage=tri("generic", "cand:tomas-v", "Tomás V., product designer", [("status", "applied, portfolio in", None),
          ("next", "screen portfolio", None)], imp=1, channel=HIRING),
      label={"needs_you": False})
S.sig(at(12, 10, 10, 0), "gmail", "m-tomas-followup", "Re: Application: Tomás Varga, product designer",
      "Following up on my application. Happy to walk through the portfolio any time this week.",
      "Tomás Varga <tomas.varga@mailbox.example>", "cand:tomas-v", thread="m-tomas-apply",
      triage=tri("generic", "cand:tomas-v", "Tomás V., product designer", [("status", "followed up, waiting on screen", None)],
          needs=True, imp=1, q="Move Tomás to a portfolio review?", opts=["Book a review", "Decline kindly"],
          rec="Book a review", match="cand:tomas-v", channel=HIRING),
      label={"needs_you": True, "ask_needed": True})
S.user(at(12, 10, 11, 0), "answer", "cand:tomas-v", value="Book a review")

# --- candidate 3: Ade (the third earns #hiring)
S.sig(at(12, 7, 15, 40), "gmail", "m-ade-referral", "Referral: Ade Okafor for founding AE",
      "Ade ran mid-market sales at a logistics startup. Worth a call this week?", "@jun <jun@northwind-app.example>", "cand:ade-o",
      triage=tri("generic", "cand:ade-o", "Ade O., founding AE", [("status", "referral from @jun", None),
          ("next", "intro call", None)], needs=True, imp=2, q="Take a call with Ade this week?",
          opts=["Yes, Thu morning", "Not now"], rec="Yes, Thu morning", channel=HIRING),
      label={"needs_you": True, "ask_needed": True})
S.user(at(12, 7, 16, 0), "answer", "cand:ade-o", value="Yes, Thu morning")
S.user(at(12, 7, 17, 30), "accept_channel", "", value=HIRING)
S.sig(at(12, 8, 9, 0), "gcal", "ev-call-ade", "Call: Ade Okafor", "Thu 10 Dec 9:30 AM ET · phone", "@jun", "cand:ade-o",
      triage=tri("generic", "cand:ade-o", "Ade O., founding AE", [("next", "Call Thu 10 Dec 9:30 AM", "2026-12-10T10:00:00-05:00")],
          imp=1, match="cand:ade-o", channel=HIRING),
      label={"needs_you": False})

# --- candidate 4: placed into the earned channel
S.sig(at(12, 9, 14, 10), "gmail", "m-lena-intro", "Intro: Lena Kowalczyk, data engineer",
      "Lena built the warehouse at a retail analytics company. Open to a first call next week?", MARA, "cand:lena-k",
      triage=tri("generic", "cand:lena-k", "Lena K., data engineer", [("status", "intro from recruiter", None),
          ("next", "first call to schedule", None)], needs=True, imp=1, q="Set up a first call with Lena?",
          opts=["Yes, next Tue", "Pass"], rec="Yes, next Tue", channel=HIRING),
      label={"needs_you": True, "ask_needed": True})
S.user(at(12, 9, 15, 0), "answer", "cand:lena-k", value="Yes, next Tue")

# --- a commitment and a customer question (not hiring)
S.sig(at(12, 7, 8, 30), "gmail", "m-inv-reminder", "Monthly investor update", "Looking forward to the November update by Friday. — Sofia",
      "@sofia <sofia@ashgrove-vc.example>", "commit:investor-update",
      triage=tri("commitment", "commit:investor-update", "November investor update", [("what", "November investor update", None),
          ("by", "me", None), ("to", "@sofia", None), ("due_at", "Fri 11 Dec", "2026-12-11T23:59:00-05:00")], imp=1,
          commit={"by": "me", "to": "@sofia", "what": "November investor update", "due": "2026-12-11T17:00:00-05:00"},
          next_={"step": "Send the update", "owner": "me", "dueAt": "2026-12-11T17:00:00-05:00"}),
      label={"needs_you": False})
S.sig(at(12, 11, 11, 0), "gmail", "m-inv-sent", "Re: Monthly investor update", "November update attached. (sent by you)", "me",
      "commit:investor-update", thread="m-inv-reminder",
      triage=tri("commitment", "commit:investor-update", "November investor update", [("status", "done", None)], imp=1,
          match="commit:investor-update", next_={"step": "Sofia reads the update", "owner": "@sofia"},
          close="resolved", close_reason="you sent the update"),
      label={"resolves": True})
S.sig(at(12, 8, 13, 0), "gmail", "m-corvid-sso", "Pilot: SSO timeline?", "Our security team needs SSO before rollout. Is it on the January roadmap?",
      "@ken <ken@corvid-retail.example>", "deal:corvid-sso",
      triage=tri("opportunity", "deal:corvid-sso", "Corvid Retail pilot", [("org", "Corvid Retail", None), ("contact", "@ken", None),
          ("what", "SSO before rollout", None), ("status", "asked about SSO timeline", None)], needs=True, imp=2,
          q="Tell Ken SSO ships in January?", opts=["Yes, January", "I'll reply"], rec="Yes, January"),
      label={"needs_you": True, "ask_needed": True})
S.user(at(12, 8, 13, 30), "answer", "deal:corvid-sso", value="Yes, January")

# --- noise
S.fyis(12, [(12, d) for d in range(7, 12)])
S.newsletters(60, [(12, d) for d in range(7, 14)], ["SaaS Weekly", "Founder Notes", "Hiring Digest", "Ops Letter"])
S.sig(at(12, 8, 8, 0), "gmail", "m-code", "Your sign-in code", "Your code is 730551. It expires in 10 minutes.",
      "Bank <no-reply@bank.example>", None, triage={**tri("fyi", "", "", []), "noise": True, "kind": "noise", "topic": None},
      label={"no_topic": True, "redact": "730551"})

# --- checks (the replay harness's vocabulary)
S.check(at(12, 9, 9, 0), "interview moved twice", topic_key="cand:priya-n", slot="next", current_contains="3:30 PM",
        superseded_contains="11:00 AM")
S.check(at(12, 13, 10, 0), "hiring week stays calm", pings_max_per_day=3, superseded_leaks=0, nags=0, lint_violations=0)

# --- oracles
CANDS = ["cand:priya-n", "cand:tomas-v", "cand:ade-o"]
S.oracle(at(12, 7, 18, 0), "mon evening: #hiring earned", moving=["cand:priya-n", "cand:ade-o", "cand:tomas-v"],
         channels=[HIRING], threads={"cand:priya-n": {"state": "open", "title": "Priya N., staff engineer",
                                                     "slots": {"next": "Tue 8 Dec 2:00 PM"}}})
S.oracle(at(12, 9, 9, 0), "wed: interview moved twice", moving=["cand:priya-n"], channels=[HIRING],
         placement={k: HIRING for k in CANDS},
         threads={"cand:priya-n": {"state": "open", "title": "Priya N., staff engineer", "slots": {"next": "3:30 PM"},
                                   "superseded": {"next": ["2:00 PM", "11:00 AM"]}}})
S.oracle(at(12, 9, 14, 30), "wed: 4th candidate placed", needs_you=["cand:lena-k"], channels=[HIRING],
         placement={**{k: HIRING for k in CANDS}, "cand:lena-k": HIRING})
S.oracle(at(12, 10, 10, 15), "thu: Tomás follows up", needs_you=["cand:tomas-v"], channels=[HIRING],
         placement={"cand:tomas-v": HIRING})
S.oracle(at(12, 11, 12, 0), "fri: investor update sent", channels=[HIRING],
         threads={"commit:investor-update": {"state": "resolved", "title": "November investor update"}})
S.oracle(at(12, 12, 10, 0), "sat stays quiet", channels=[HIRING], quiet=True)
S.write()
