# Organization Afi briefs and Today history

## Schedule a morning brief, wrap or notes through the day

Choose the morning and wrap times in your timezone and turn on notes
through the day separately. The brief reads recorded task facts across the
organization workstreams you can see. Settings show the configured model,
the price ceiling per run, your daily cap and the next scheduled time.

Approve the quote to turn on paid runs. The approval lasts seven days.
Afi skips unchanged inputs, checks the cap over the last 24 hours and
limits notes through the day to the number you approved. Turn off all
schedules to stop future calls.

If the provider cannot confirm the charge, Afi keeps the reserved amount
and pauses the schedule. Approve a fresh quote to resume. A recorded
overrun also pauses the schedule and shows the actual charge.

## Reopen a recorded Today

Today history keeps brief paragraphs, task references, completed work,
standing order runs and task counts recorded by scheduled observations.
Pick the date and timezone used when it was recorded. Your history is
private to you, and a day can disappear if you lose access to a workstream
it refers to.

## Watch GitHub mentions in your organization

Connect GitHub and choose repositories the organization watches. Enter
the GitHub handles whose mentions you want to see. A snapshot reads using
your GitHub connection and reports matching issue and pull request numbers,
when the read finished, or why the source could not be read. Mail, Slack
and calendar need viewer connections available to the organization server.

## Capture Today without a schedule

Choose the current date in your timezone and approve a capture quote.
Capturing records the current task counts and references to Factory jobs
in your visible workstreams. It costs $0 and uses the recorded work facts.
Reopening the capture checks whether you can still see its Factory jobs.

## Connect mail, Slack or calendar to Afi

Select a source and open its connection URL. Approve read access in your
browser, then enter the receipt in Afi. Enable the watch for that connection.
Gmail shows Inbox totals and names the mailbox it reads once a read has
succeeded; it cannot count only today's mail. Slack uses your search phrases,
and calendar shows
primary calendar events for the current day in your timezone: each event's
time, title, location, guests and rooms as your calendar gives them. Event
details are read live for you and are not stored by the organization.

Your organization operator configures the provider app once. If the app is
unavailable, the source shows its setup status. Revoking the connection clears
the credential stored by the organization and turns off its watch.

## Pause a standing order after failed or rejected runs

Afi's preferences in a project can set **Pause after N runs** (1 to 100; off
by default). A standing order Afi wrote for you switches itself off, before it
would run again, once its newest N finished runs in a row failed, never
reported back, or were answered **Not right**. A run that finished, was
skipped with **Skip this one**, or is still waiting or working ends or leaves
the streak. The order keeps its settings; switch it back on to run it again.
Orders a person wrote are never paused this way.

## Ask Afi to pause a standing order — switch one off for now, keep it, turn it back on

In a project's private chat with Afi, name the standing order and ask it to
pause that order. Afi switches it off as you would, so the orders list shows it
off straight away; its schedule, budget, trust and history are kept.

Pausing is not deleting. The order stops running, and it does not make up the
runs it missed: switched back on, it starts again at its next slot. Only a
person who looks after the project can pause its orders, and Afi pauses an
order only when asked — it does not switch one on.
