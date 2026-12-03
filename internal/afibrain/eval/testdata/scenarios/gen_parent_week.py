"""Synthetic parent week (Mon 14 – Sun 20 Dec 2026). Writes parent-week.jsonl.
Tests: school + health threads, calendar changes that supersede (dentist moved, early
dismissal moved), #health earned while a 3rd school thread does not open a 2nd channel the
same week (one new channel a week), an Ask that reaches @sam, and a quiet Saturday."""
import random
from scenlib import Scenario, at, tri

random.seed(13)
S = Scenario("parent-week")
SCHOOL = "Maplewood Public School <office@maplewood-ps.example>"

# --- school
S.sig(at(12, 14, 8, 10), "gmail", "m-slip", "Permission slip: Science Centre trip (Thu)",
      "Grade 3 visits the Science Centre on Thu 17 Dec. Please sign the slip and pay C$12 by Wed 16 Dec.", SCHOOL,
      "school:science-trip",
      triage=tri("generic", "school:science-trip", "Kai's Science Centre trip", [("status", "slip and C$12 due Wed 16 Dec", None),
          ("next", "sign the slip by Wed 16 Dec", "2026-12-16T23:59:00-05:00")], needs=True, imp=1,
          q="Sign Kai's Science Centre slip and pay C$12?", opts=["Sign and pay", "Kai stays back"], rec="Sign and pay",
          deadline="2026-12-16T23:59:00-05:00"),
      label={"needs_you": True, "ask_needed": True})
S.user(at(12, 14, 19, 30), "answer", "school:science-trip", value="Sign and pay")
S.sig(at(12, 15, 7, 30), "gcal", "ev-early-dismissal", "Early dismissal Friday", "Fri 18 Dec · dismissal at 12:30 PM", "Maplewood PS calendar",
      "school:early-dismissal",
      triage=tri("generic", "school:early-dismissal", "Friday early dismissal", [("status", "Fri 18 Dec dismissal 12:30 PM", "2026-12-18T13:00:00-05:00")],
          needs=True, imp=1, q="Ask @sam to pick Kai up at 12:30 PM Friday?", opts=["Ask @sam", "I'll pick up"], rec="Ask @sam"),
      label={"needs_you": True, "ask_needed": True})
S.user(at(12, 15, 8, 0), "answer", "school:early-dismissal", value="Ask @sam")
S.sig(at(12, 16, 9, 0), "gmail", "m-conference", "Parent-teacher interviews: book a slot",
      "Interviews run Thu 7 Jan. Slots open now; the 5:10 PM slot is free.", SCHOOL, "school:conference",
      triage=tri("generic", "school:conference", "Parent-teacher interview", [("status", "slots open for Thu 7 Jan", None),
          ("next", "book a slot", None)], needs=True, imp=1, q="Book the Thu 7 Jan 5:10 PM slot?", opts=["Book 5:10 PM", "Pick another"],
          rec="Book 5:10 PM"),
      label={"needs_you": True, "ask_needed": True})
S.user(at(12, 16, 12, 0), "answer", "school:conference", value="Book 5:10 PM")
S.sig(at(12, 17, 16, 0), "gcal", "ev-early-dismissal", "Early dismissal moved: 11:45 AM", "Fri 18 Dec · dismissal now at 11:45 AM",
      "Maplewood PS calendar", "school:early-dismissal", version="2",
      triage=tri("generic", "school:early-dismissal", "Friday early dismissal", [("status", "Fri 18 Dec dismissal 11:45 AM", "2026-12-18T12:15:00-05:00")],
          needs=True, imp=2, q="Tell @sam pickup is now 11:45 AM?", opts=["Tell @sam", "I'll pick up"], rec="Tell @sam",
          match="school:early-dismissal"),
      label={"needs_you": True, "ask_needed": True, "supersedes": "status"})
S.user(at(12, 17, 16, 45), "answer", "school:early-dismissal", value="Tell @sam")

# --- health (three threads by Tue evening earn #health)
S.sig(at(12, 14, 12, 0), "gcal", "ev-dentist", "Dentist: Kai", "Thu 17 Dec 4:00 PM · Bloor Family Dental", "Bloor Family Dental",
      "appt:dentist-kai",
      triage=tri("meeting_prep", "appt:dentist-kai", "Kai's dentist", [("start_at", "Thu 17 Dec 4:00 PM", "2026-12-17T17:00:00-05:00")],
          imp=1, channel="health"),
      label={"needs_you": False})
S.sig(at(12, 14, 15, 0), "gmail", "m-checkup", "Reminder: Kai's annual checkup",
      "Kai's annual checkup is due. Book online before 31 Dec.", "Dr. Imani Osei's office <frontdesk@riverside-peds.example>",
      "health:checkup-kai",
      triage=tri("generic", "health:checkup-kai", "Kai's annual checkup", [("status", "due, book before 31 Dec", None)],
          needs=True, imp=1, q="Book Kai's checkup for Tue 5 Jan 10:00 AM?", opts=["Book Tue 5 Jan", "Later"], rec="Book Tue 5 Jan",
          channel="health"),
      label={"needs_you": True, "ask_needed": True})
S.sig(at(12, 15, 10, 20), "gmail", "m-dentist-move", "Bloor Family Dental: your appointment has moved",
      "Kai's appointment is now Fri 18 Dec 9:30 AM.", "Bloor Family Dental <hello@bloordental.example>", "appt:dentist-kai",
      triage=tri("meeting_prep", "appt:dentist-kai", "Kai's dentist", [("start_at", "Fri 18 Dec 9:30 AM", "2026-12-18T10:30:00-05:00")],
          imp=1, match="appt:dentist-kai", channel="health"),
      label={"needs_you": False, "supersedes": "start_at"})
S.sig(at(12, 15, 10, 25), "gcal", "ev-dentist", "Dentist: Kai (moved)", "Fri 18 Dec 9:30 AM · Bloor Family Dental", "Bloor Family Dental",
      "appt:dentist-kai", version="2",
      triage=tri("meeting_prep", "appt:dentist-kai", "Kai's dentist", [("start_at", "Fri 18 Dec 9:30 AM", "2026-12-18T10:30:00-05:00")],
          imp=1, match="appt:dentist-kai", channel="health"),
      label={"needs_you": False})
S.user(at(12, 15, 18, 0), "answer", "health:checkup-kai", value="Book Tue 5 Jan")
S.sig(at(12, 15, 16, 30), "gmail", "m-refill", "Prescription ready for pickup", "Kai's prescription is ready. Pick up by Sat 19 Dec.",
      "Queen St Pharmacy <rx@queenst-pharmacy.example>", "health:rx-kai",
      triage=tri("generic", "health:rx-kai", "Kai's prescription", [("status", "ready for pickup", None),
          ("next", "pick up by Sat 19 Dec", "2026-12-19T18:00:00-05:00")], imp=1,
          next_={"step": "Pick up the prescription", "owner": "me", "dueAt": "2026-12-19T18:00:00-05:00"}, channel="health"),
      label={"needs_you": False})
S.user(at(12, 15, 17, 30), "accept_channel", "", value="health")
S.sig(at(12, 17, 18, 0), "gmail", "m-refill-done", "Thanks for picking up your prescription", "Picked up Thu 17 Dec.",
      "Queen St Pharmacy <rx@queenst-pharmacy.example>", "health:rx-kai", thread="m-refill",
      triage=tri("generic", "health:rx-kai", "Kai's prescription", [("status", "picked up", None)], imp=0, match="health:rx-kai",
          channel="health", next_={"step": "Nothing until the next refill", "owner": "afi"},
          close="resolved", close_reason="you picked it up"),
      label={"resolves": True})

# --- a calendar change that only informs
S.sig(at(12, 14, 7, 45), "gcal", "ev-soccer", "Soccer practice", "Wed 16 Dec 5:30 PM · Dufferin field", "Club calendar", "event:soccer-kai",
      triage=tri("generic", "event:soccer-kai", "Kai's soccer practice", [("status", "Wed 16 Dec 5:30 PM practice", "2026-12-16T19:00:00-05:00")],
          imp=0), label={"needs_you": False})
S.sig(at(12, 16, 13, 0), "gcal", "ev-soccer", "Cancelled: Soccer practice", "Wed 16 Dec practice cancelled (field closed)", "Club calendar",
      "event:soccer-kai", version="2",
      triage=tri("generic", "event:soccer-kai", "Kai's soccer practice", [("status", "cancelled, field closed", None)], imp=1,
          match="event:soccer-kai"),
      label={"needs_you": False, "supersedes": "status"})

# --- noise (Saturday has only this)
S.fyis(8, [(12, d) for d in range(14, 21)], sender="Maplewood Library <library@maplewood-ps.example>", subject="Library week")
S.newsletters(50, [(12, d) for d in range(14, 21)], ["Maplewood PTA News", "Parenting Weekly", "Recipe Box"])
S.sig(at(12, 19, 9, 15), "gmail", "m-promo", "Weekend toy sale", "40% off everything this weekend only.",
      "Toy Barn <deals@toybarn.example>", None, triage={**tri("fyi", "", "", []), "noise": True, "kind": "noise", "topic": None},
      label={"no_topic": True})

# --- checks
S.check(at(12, 15, 11, 0), "dentist moved", topic_key="appt:dentist-kai", slot="start_at", current_contains="9:30 AM",
        superseded_contains="4:00 PM")
S.check(at(12, 19, 10, 0), "saturday is quiet", today_needs_you_max=0, pings_max_per_day=3, superseded_leaks=0, nags=0)

# --- oracles
S.oracle(at(12, 14, 9, 0), "mon morning: the slip", needs_you=["school:science-trip"], moving=["event:soccer-kai"])
S.oracle(at(12, 15, 11, 0), "tue: dentist moved", needs_you=["health:checkup-kai"], moving=["appt:dentist-kai"],
         threads={"appt:dentist-kai": {"state": "open", "title": "Kai's dentist", "slots": {"start_at": "Fri 18 Dec 9:30 AM"},
                                       "superseded": {"start_at": ["4:00 PM"]}}})
S.oracle(at(12, 15, 18, 30), "tue evening: #health earned", channels=["health"],
         placement={"appt:dentist-kai": "health", "health:checkup-kai": "health", "health:rx-kai": "health"})
S.oracle(at(12, 16, 10, 0), "wed: one new channel a week", needs_you=["school:conference"], channels=["health"],
         placement={"school:science-trip": "", "school:early-dismissal": "", "school:conference": ""})
S.oracle(at(12, 17, 16, 30), "thu: dismissal moved", needs_you=["school:early-dismissal"], channels=["health"],
         threads={"school:early-dismissal": {"state": "waiting_you", "title": "Friday early dismissal",
                                             "slots": {"status": "11:45 AM"}, "superseded": {"status": ["12:30 PM"]}},
                  "health:rx-kai": {"state": "open"}})
S.oracle(at(12, 19, 10, 0), "saturday stays quiet", channels=["health"], quiet=True,
         threads={"health:rx-kai": {"state": "resolved"}, "appt:dentist-kai": {"state": "resolved|expired"}})
S.write()
