# Your phone

## Connect my phone — can I use codeaf on my phone, and how do I add a phone?

Yes. Pair the phone app once, at any one of your computers, and every computer you have paired serves it. The phone never holds your keys.

1. On a computer, open `/devices` (or `/settings` and then Devices) and press `a`, which is `a add a phone`. When sync is on it shows:
   - `add a phone: open this link on your phone, then choose a computer in the app:`
   - the setup link, which starts `workaf://setup?v=1&sync=` and names this computer's sync address
   - `The phone then shows its own link; paste it here with /pair.`
   When sync is off it says `sync is off on this computer, so a phone cannot connect yet.` and shows no link.
2. Open the setup link on the phone and choose a computer in the app. The phone shows its own pairing link: a 10-character code, a dot and a key, and a four-digit check number.
3. On the computer, paste that link or `code.key` into `/pair`. The card says `A phone wants to connect.`, then `With Watch it can read chats, outputs, Library pages and saved allows. With Type it can start work, answer and revoke saved allows.`, then `Check number` with four digits, and to approve only if the phone shows the same number.
4. Compare the number with the phone and press `a` to approve (`d` declines, `esc` leaves it for later). From a terminal without the screen, run `codeaf pair approve <link-or-token>`, or add `--check <n>` with the number the phone shows: a number that does not match approves nothing and says `that check number does not match. Nothing was approved.`

When it is approved codeaf says `<name> is now paired as a phone. It can start chats and answer on every computer you have paired. Remove it in /devices.`

If the link was copied without its key, codeaf says `that link has no key; copy the whole link from the phone`. If the request does not match its link it says `that request does not match its link. Nothing was approved.`

A computer that has never been paired with anything keeps quiet and makes no requests to the sync address. Approving a phone lets it make only the requests that serving that phone needs, so one computer and a phone are enough. Removing the last phone makes that computer quiet again.

## Start a chat on a computer from my phone

Tap `+` in the phone app, pick which of your computers should run the chat, write the first message and send it. The chat starts on that computer and on no other.

- **The computer is on and codeaf is running there:** the chat starts at once and the reply appears on the phone as it is written.
- **The computer is off or asleep:** the request waits for up to one hour. If the computer comes back inside that hour the chat starts, once. After the hour the phone says the request expired and nothing starts.
- **The computer cannot do it:** the phone shows that the computer could not start the chat. Check that computer, then try again from the phone.

Other requests from the phone (a message to a chat, an answer, stopping a chat) wait up to a day, and only the computer that has that chat runs them. A chat that has moved to another computer is refused, not run twice.

## Does my phone work while relay storage is off — can I still start a chat and see its reply?

Yes. With storage off (Settings → Devices shows `relay storage` as off; see *Request access to relay storage*) the service keeps no chat or file content, and a phone is not stopped by that. Starting a chat, sending to it, stopping it, answering its questions and reading its replies all work as usual, because they travel between the phone and the computer sealed in the phone's own slots and queue, and those are not chat storage. A chat the phone starts is recorded in the directory as held by that computer, with no title and no folder name, and none of its content is uploaded.

What storage off still means for that chat is what it means for a chat you start at the keyboard:

- It lives on the computer you picked. If that computer is lost, nothing stored for you can bring the chat back.
- It moves to another of your computers only the way any chat does while storage is off: by blind pass-through while both computers are running codeaf, and not at all with `CODEAF_PASSTHROUGH=off`. *Blind pass-through* has the steps.
- A request waiting for a computer that is off still waits up to the hour or day above, sealed so only that computer can read it, and is removed when the computer takes it or it expires.

The phone never needs storage approved to work.

## Which chats does my phone show for a computer, and why is one missing?

For each computer the phone shows the chats on that computer that no other computer has open: the ones it is running now, and the ones it was running when it was stopped. Closing codeaf on a computer, or restarting `codeaf phone serve`, does not make its chats disappear from the phone; they stay listed under that computer until another computer takes one.

A chat you continue on another computer moves there. It is listed under the computer that has it now and no longer under the first one, because the copy left behind is out of date.

A new chat with nothing typed in it does not stay in the list. The list never shows a chat nobody has said anything in, so the chat appears once its first message is sent.

If you send a message, an answer or a stop to a chat that its computer had stopped, that computer takes the chat back first and then does what you asked. If another computer took the chat in the meantime, the computer that was asked refuses, and nothing runs twice.

## What can my phone do?

A paired phone appears in `/devices` and in `codeaf devices` after your computers, with the word `phone` and `starts chats, answers`.

It can:

- start a chat on a computer you choose;
- read your chats and their latest replies on every paired computer;
- send a message to a chat, and stop one;
- answer the questions an agent asks while it works.

It cannot:

- answer a question that would do something that cannot be undone, such as deleting or publishing, unless you confirm with Face ID or your fingerprint on the phone. Without that the computer refuses it;
- lead the computers: a phone cannot be the coordinating computer;
- reach your keys or browse folders on your computers. The phone can download a recorded output from a chat you can watch.

## My phone says a computer is offline

A computer answers your phone only while codeaf is running on it: the app, or `codeaf phone serve` in a terminal. Closing every codeaf window on a laptop leaves that laptop offline to the phone until you open the app again.

For a computer with no window open, such as a workstation or a server you keep awake, run `codeaf phone serve`. It says `serving your phone on this computer. ctrl+c stops it.` and keeps going until you stop it. If the app is already open on that computer it says `codeaf app is open on this computer and is already serving your phone.` and does nothing more.

`codeaf phone serve --home <folder>` serves from that state folder from the moment it starts and reads nothing from the default one.

If you run `codeaf phone serve` on a computer that has never been paired with a phone or another computer, it says `no phone is paired with this computer yet. Approve one first, then run this again.` and stops without sending anything.

While a computer is offline, a new chat for it waits up to one hour, as above.

## Why won't the app open while phone serve is running

Only one of the app and `codeaf phone serve` can hold a codeaf home at a time, because two engines on one home would both spend on the same work. Whichever starts first keeps the home.

- **The app first:** `codeaf phone serve` says `codeaf app is open on this computer and is already serving your phone.` and does nothing more.
- **`codeaf phone serve` first:** opening the app on that home stops at once with `codeaf phone serve is running on this computer; stop it, then open the app again.` The command keeps serving your phone. Press ctrl+c in its terminal, then open the app.

A computer with no phone paired says `no phone is paired with this computer yet. Approve one first, then run this again.` and does not hold the home, so the app opens as usual.

## Does adding a phone share my chats between my computers?

No. Adding a phone does not start sharing chats between computers. A computer you have only paired with a phone stays on its own: its chats are not published for any other computer, there is no second computer to read them, and it does not take part in your other computers' sync. It sends the phone only what the phone shows, sealed so that only that phone can read it, and the requests it needs to find the phone and answer it.

Chats start moving between your computers when you pair a second computer with `/pair`, not when you add a phone. Approving a computer is what ends the "never paired" state, because that computer is given your keys. Approving a phone never does.

## My phone was lost or stolen

Remove it from any one of your paired computers:

- **On the screen:** open `/devices`, move to the phone, press `r`, then `y`. It asks `remove <name>? it must pair again to come back  ·  y removes  ·  any other key keeps it`, and then says `<name> was removed — it can no longer reach your chats.`
- **From a terminal:** `codeaf devices revoke <name>`. Two phones often share one name, because each arrives under the name its app gave it. `codeaf devices revoke "<name>" --all` removes every phone of that name, or `codeaf devices revoke "<name> #<suffix>"` removes one, the suffix being the one `codeaf devices` prints.

If you reach the limit of 16 phone enrollments, remove an old phone with the same command. The next pairing can reuse that slot.

Every one of your computers stops serving it, whatever was waiting for it is cleared, and your computers remember the removal, so an old copy of the device list cannot let it back in.

The phone never held your identity, your sync keys or your provider keys, so removing it is all there is to do. You do not need to rotate anything.

## Why does an older computer not accept my phone's link?

A phone's pairing link has a 10-character code, and a link from another computer has an 8-character one. A codeaf from before phones existed only knows the 8-character kind, so given a phone's link it says what it always said about a link it cannot read: `that is not a codeaf pairing link or code; it looks like https://codeaf.agentfield.ai/p/k7m2q9xd#... or k7m2q9xd.<key>`. That older build cannot be changed. Update codeaf on that computer and paste the phone's link again.

That is deliberate: a computer that cannot recognise a phone's link cannot mistake it for a computer and hand it your keys.

## The phone and your keys

The phone makes its own keys and keeps them. When you approve it, this computer gives it only a certificate for those keys, your identity's public key and this computer's signed card, sealed so that only the phone can read it. Your identity's secret, your sync keys and your provider keys are never sent to the phone, and nothing in between can read what passes between the phone and your computers.

If phone serving pauses with a message that the device list on this sync address is older than one this computer saw, the service behind that address was probably reset. Chats and sync are untouched; only the phone is paused. Look at `/devices`, and if that is what happened, run `codeaf phone serve --accept-older-list`. It says `accepted the older device list. Phones paired before the reset must pair again.` and keeps serving.

## Live phone reads and Watch and Type

A paired phone can ask an awake computer for recent messages, questions and
work. The computer checks that the phone can watch and that it holds the chat.
If the computer is asleep, the phone can show its last saved view. Type governs
queued actions such as sending, starting and answering on that computer. A
queued action refused because Type is off reports `type_denied`. Use
`codeaf devices permit <phone> --watch off` or
`codeaf devices permit <phone> --drive off` on the executor to change a switch.

## Pause, resume or stop work from a phone

With Watch and Type allowed for this computer, you can stop a task in a
Personal chat it holds or stop a job in its Personal Factory. Stop uses
the same control as on the computer. For a Factory job that has changed
since you opened it, refresh the job before trying again.

## Needs you and changes on a phone

Needs you shows questions from chats this computer holds, with what is
waiting, what was put aside, and what was answered. The changes feed also
reports finished work and spending as the phone catches up. In an organization
it shows the Factory jobs and workstream questions the signed-in person can see.

## Answer or snooze from your phone

Open Needs you to answer an up-to-date decision, send words with a choice or
snooze it to a specific time. If another answer already won, the receipt shows
the winner when the computer has that record. A decision that expired and a
decision the computer could not confirm have separate receipts.

## Start a Personal chat from your phone

Choose the computer, the chat's working context and a model. The phone can
ask the computer to estimate the first exchange before you send. The quote
expires, and a start reaches only the computer you chose. Repeating a start
with its existing request key returns the original receipt.

## Phone notifications, Quiet and followed work

When your computer or organization has phone push configured, enable
notifications in the phone app to receive blocking questions and updates
from followed work. A question that is no longer waiting is withdrawn.
Quiet and the daily limit control new alerts. A Live Activity keeps
updating and ends when the followed work finishes, even during Quiet or
after the daily alert limit. Open Needs you for the current question and
actions. To stop delivery, turn off notifications for that connection in
the app, remove the paired phone, or end its organization session.

## Find history and steer a chat from your phone

Open chat history to jump by day and turn or search older messages. A
message search hit opens at its entry. Where your phone grant offers the
controls, steer a running turn at its next step, or queue words for after
the turn. The phone can show when those words enter the conversation.

## Open Personal projects, tasks, crews and Factory from your phone

With the phone work grant, open projects and the chats the computer
holds, read a task's own conversation, or open a crew and its traffic.
You can send a task note or message a specific crew member. Factory
shows this computer's jobs and step progress. Its controls include
filing a backlog job, pausing, resuming and following a job. Factory
gate answers on Personal require the phone's identity confirmation.

## Ask about decision evidence on your phone

Open a decision's evidence to see the recorded facts that led to it.
An aside keeps those facts fixed and stays private for 24 hours. A
model-based aside shows a quote before you confirm. The aside cannot
answer the decision or act on the work. When you answer, choose Share
aside if you want part of its explanation to go with your words.

## Start a crew or file a Factory job from a phone

Where the executor offers these kinds, choose an existing manager chat
to create a crew with a goal, or choose a repository and file a Personal
Factory job in backlog. The phone can suggest a kind from the words
before you confirm. Arranging a crew or filing a backlog job starts
without a model charge. If the phone says “Start Personal Factory on
this computer to file a backlog job,” open Factory on the computer and
start your Personal Factory. Then submit a fresh start from the phone.

## Read Library pages and see Personal Factory runners from a phone

On a newly approved phone, turn on Watch to browse published Personal Library pages on the connected computer. The computer serves these pages directly when it is online. If the phone was approved before Library reading was available, pair it again to grant that access.

When Personal Factory is serving on that computer, Watch also lets you see the runners it shows you, their capacity, and their active visible jobs. A remote organization uses its own signed-in Work, Library, and Factory views.

## Download a chat output or revoke Always Allow on a phone

With Watch on, a newly approved phone can see recorded outputs in a chat
held by its computer. Available files up to 32 MiB can be downloaded.
If a file changed since you looked, refresh the list before downloading.

Watch also lets you inspect saved Always Allow answers. With Type on, you
can revoke a saved answer you just reviewed. A decision made in the meantime
can change that answer, so reload it if the revocation is refused.

## Ask about a Library page or review receipts on a phone

On a compatible executor, open a published Personal Library page and
choose a priced model to ask about it. Confirm the estimate to send one
read-only request. Find the answer in the receipt. If the page changed,
reopen it and request a new quote. Long pages can be read in the app.

Receipts lists the new phone operations the computer or organization has
recorded for you. Open an operation to see whether its changes settled.
