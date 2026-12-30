package manual

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/shell"
)

const desktopHomebrewQuestion = "the agent says gh or brew is command not found in the desktop app, why is Homebrew missing from PATH"

// RETRIEVAL IS THE FEATURE, NOT THE PAGES.
//
// The chat manual is only worth having if a question asked in a person's own
// words reaches the page that answers it. Pages that are complete and correct
// and unreachable are pages the chat will talk over the top of, improvising
// exactly as it would with no manual at all.
//
// So the corpus is tested the way it is used: real questions, in the words
// somebody would actually type, against the number of sections the belt tool
// actually hands the model ([DefaultResults]). A question that stops reaching
// its page is a regression in the manual even when every page still reads well,
// and it is usually fixed by writing the asker's words into a heading rather
// than by touching this list.
func TestTheChatManualAnswersTheQuestionsPeopleAsk(t *testing.T) {
	asked := []struct {
		question string
		page     string
	}{
		{"how do I give you my API key safely", "giving-a-password-or-token"},
		{"what is My space", "my-space"},
		{"is there a private place for me inside the organization", "my-space"},
		{"can the org admin see what is in my space", "my-space"},
		{"who pays for my chats in the organization", "my-space"},
		{"my space chat says this month's limit is reached", "my-space"},
		{"does a chat in the organization keep going if I close my laptop", "my-space"},
		{"can I make a task in My space", "my-space"},
		{"how do I move a document from my space into a workstream", "my-space"},
		{"undo moving a file out of my space into a workstream", "my-space"},
		{"how do I make my own agent in the organization", "organization-agents"},
		{"share my agent into a workstream so the team can use it", "organization-agents"},
		{"can the operator see my agents", "organization-agents"},
		{"can my shared agent do a task in the workstream", "organization-agents"},
		{"is there a shared library in my organization", "organization-library"},
		{"how do I add a document to the org library", "organization-library"},
		{"can everyone in the organization read the library pages", "organization-library"},
		{"can the chat look things up in the organization library", "organization-library"},
		{"remove a page from the organization library", "organization-library"},
		{"upload our brand voice file to the organization library", "organization-library"},
		{"how does an agent get on the organization's list", "organization-agents"},
		{"does the factory prove to AgentField that a run is its own", "factory-agentfield"},
		{"my job says AgentField did not accept this factory's proof that the run is its own", "factory-agentfield"},
		{"AgentField needs this factory to show the run is its own and the link is not up", "factory-agentfield"},
		{"the proof that the run is its own had run out, what do I do", "factory-agentfield"},
		{"approve an agent for everyone in the organization", "organization-agents"},
		{"chat with my Copywriter agent instead of Afi", "organization-agents"},
		{"which agents can a task in this workstream be given to", "organization-agents"},
		{"run the workstream agent on the organization's server instead of a laptop", "organization-workstream-agent"},
		{"does the server's Afi know what today's date is in my time zone", "organization-workstream-agent"},
		{"where do I put the organization's model key for the server", "organization-workstream-agent"},
		{"what can't the agent do on the driver's laptop", "organization-workstream-agent"},
		{"can Afi draw a canvas in an organization workstream", "organization-workstream-agent"},
		{"ask the server's Afi for a social launch card set on a canvas", "organization-workstream-agent"},
		{"where does a canvas Afi made in the organization show up", "organization-workstream-agent"},
		{"who can change a workstream's people and rules", "workstream-people-and-rules"},
		{"how do I start a new workstream", "workstream-new-setup"},
		{"Afi proposed a card for my workstream, what does Create workstream do", "workstream-new-setup"},
		{"can I set up a workstream myself without Afi", "workstream-new-setup"},
		{"who is told when I create a workstream", "workstream-new-setup"},
		{"do workstream tasks start automatically when what they depend on is done", "organization-workstream-tasks"},
		{"hold a workstream task for my Start instead of starting automatically", "organization-workstream-tasks"},
		{"I answered the question on a task that still waits on other work, why did it not start", "organization-workstream-tasks"},
		{"how do I invite someone to my organization by email", "inviting-people"},
		{"how do I start a new organization", "organization-start"},
		{"can Afi set up my whole organization for me", "organization-start"},
		{"the set-up button failed halfway, what now", "organization-start"},
		{"I want to set up the organization by hand without Afi", "organization-start"},
		{"what is still to set up on Work", "organization-start"},
		{"what does org_propose_setup do", "organization-start"},
		{"can I give a task to someone who hasn't joined yet", "inviting-people"},
		{"the invite link expired, how do I send it again", "inviting-people"},
		{"does the server send the invite email", "inviting-people"},
		{"what happens to someone's tasks when I remove them from the organization", "inviting-people"},
		{"I invited someone and they never joined, what happens to their task", "inviting-people"},
		{"who answers my questions when I'm on holiday", "workstream-people-and-rules"},
		{"how do I get fewer asks, can Afi stop asking me about wording", "workstream-people-and-rules"},
		{"Afi suggests loosening the rule, what does Not now do", "workstream-people-and-rules"},
		{"who is doing this task, Afi or an agent?", "organization-workstream-tasks"},
		{"delete a workstream task and undo it", "organization-workstream-tasks"},
		{"do files stay when I delete a workstream task", "organization-workstream-tasks"},
		{"how do I change who does a task", "organization-workstream-tasks"},
		{"afi gave marco's review to me instead of him", "organization-workstream-tasks"},
		{"give a task to afi and take it back", "organization-workstream-tasks"},
		{"what does Your chat mean on a task", "organization-workstream-tasks"},
		{"why does Afi's task say asks you and not running", "organization-workstream-tasks"},
		{"control click to select several tasks with the Afi pane open", "organization-workstream-tasks"},
		{"hand a task from Afi to Lena", "organization-workstream-tasks"},
		{"what does for Marco mean on a task row", "organization-workstream-tasks"},
		{"can Afi see my chats in a workstream", "workstream-chats-and-tools"},
		{"does leaving a chat stop what it is doing", "workstream-chats-and-tools"},
		{"can I start a chat in my organization's workstream", "workstream-chats-and-tools"},
		{"can I put a workstream inside another workstream", "workstream-people-and-rules"},
		{"how much can an agent spend before it asks me in a workstream", "workstream-people-and-rules"},
		{"what happens to someone's tasks when I remove them from a workstream", "workstream-people-and-rules"},
		{"what does the orange dot with a number next to a workstream mean", "workstream-people-and-rules"},
		{"how many things are waiting on me in each workstream", "workstream-people-and-rules"},
		{"add an automation to my workstream every Monday", "workstream-people-and-rules"},
		{"why does this workstream task say it came from an automation", "workstream-people-and-rules"},
		{"can a workstream automation run when a release ships", "workstream-people-and-rules"},
		{"does my organization automation run on my laptop with a shell", "workstream-people-and-rules"},
		{"can my teammates see the automations in our organization workstream", "workstream-people-and-rules"},
		{"what happens to running tasks when I archive a workstream", "workstream-people-and-rules"},
		{"keep files in the parent when I archive a workstream inside it", "workstream-people-and-rules"},
		{"my mac went to sleep, is my workstream work lost", "workstream-people-and-rules"},
		{"can the server's workstream agent run commands or change the repository", "organization-workstream-agent"},
		{"where did my workstream pages and sources go", "workstream-files"},
		{"how do I restore a file I deleted from a workstream", "workstream-files"},
		{"can Afi edit my document directly or only suggest", "workstream-files"},
		{"who can see my chats inside a workstream", "workstream-chats-and-tools"},
		{"can my teammates see the name of my chat in the workstream", "workstream-chats-and-tools"},
		{"why did the agent not do what the comment asked", "workstream-chats-and-tools"},
		{"does every chat in a workstream turn into a task", "workstream-chats-and-tools"},
		{"why did Afi make so many tiny tasks", "workstream-chats-and-tools"},
		{"how many tasks does Afi break big work into", "workstream-chats-and-tools"},
		{"where do the steps of a task go", "workstream-chats-and-tools"},
		{"how do I steer the agent on a workstream task", "organization-workstream-tasks"},
		{"where did the Tell Afi box under Working go", "organization-workstream-tasks"},
		{"how do I switch the task box from comment to tell afi", "organization-workstream-tasks"},
		{"Afi proposed tasks as cards, how do I add them", "organization-workstream-agent"},
		{"nothing happened after Afi planned the tasks, where are they", "organization-workstream-agent"},
		{"who is told when I add Afi's tasks", "organization-workstream-agent"},
		{"how do I change a task afi already finished without reopening it", "organization-workstream-tasks"},
		{"what does Revise with this do", "organization-workstream-tasks"},
		{"will afi make a chat to coordinate the plan on the org server", "organization-workstream-tasks"},
		{"see what the agent is doing on a task in my workstream", "organization-workstream-tasks"},
		{"who can see the working conversation of a task", "organization-workstream-tasks"},
		{"what does a good task brief need goal deliverable acceptance", "organization-workstream-tasks"},
		{"does the next agent get the release notes the earlier task wrote", "organization-workstream-tasks"},
		{"what is the hand-off note when a task is done", "organization-workstream-tasks"},
		{"the agent can't do the task because it has no web access", "organization-workstream-tasks"},
		{"which tasks will ask me before they post or send something", "workstream-people-and-rules"},
		{"how do I let Afi publish without asking me", "workstream-people-and-rules"},
		{"what does asks first mean on a plan", "workstream-people-and-rules"},
		{"what was the result checked against, how many decisions", "organization-workstream-tasks"},
		{"why did my task ask me to paste their text instead of failing", "organization-workstream-tasks"},
		{"open a workstream chat as its own tab", "workstream-chats-and-tools"},
		{"did Afi save the brief to my Library", "workstream-chats-and-tools"},
		{"where is the Decisions panel", "workstream-chats-and-tools"},
		{"why does Afi show me a task id", "workstream-chats-and-tools"},
		{"I told Afi you coordinate it, where did the work go", "workstream-chats-and-tools"},
		{"what does Change the plan do on a batch of tasks", "workstream-chats-and-tools"},
		{"who decides an Ask on a task", "workstream-asks-and-decisions"},
		{"add my view to Marco's question", "workstream-asks-and-decisions"},
		{"how do I ask Marco a question on a task", "workstream-asks-and-decisions"},
		{"accept Afi's answer on all the quick asks", "inbox"},
		{"take a task back from the agent running it", "inbox"},
		{"hand an ask to someone else to decide", "inbox"},
		{"what does can be undone mean on an ask", "workstream-asks-and-decisions"},
		{"ask a teammate to decide something before the task goes on", "workstream-asks-and-decisions"},
		{"Priya asked me something, can I answer in my own words", "workstream-asks-and-decisions"},
		{"where is the list of decisions", "workstream-asks-and-decisions"},
		{"withdraw a decision I made", "workstream-asks-and-decisions"},
		{"why was my task paused against a decision", "workstream-asks-and-decisions"},
		{"what did the agent decide without asking", "workstream-asks-and-decisions"},
		{"the agent is still answering someone else, how do I stop it", "organization-workstream-agent"},
		{"can my colleagues read what I ask Afi in our organization workstream", "organization-workstream-agent"},
		{"Afi on the server wrote pages titled Task instead of making tasks", "organization-workstream-agent"},
		{"who can answer a task's question in a workstream", "organization-workstream-tasks"},
		{"someone left the workstream, who gets their tasks", "organization-workstream-tasks"},
		{"a file changed while my task was running", "organization-workstream-tasks"},
		{"my task says interrupted after codeaf restarted", "organization-workstream-tasks"},
		{"my task is stuck on running after the server restarted", "organization-workstream-tasks"},
		{"my task says queued 2nd, why is it not running", "organization-workstream-tasks"},
		{"how many tasks can run at once in a workstream", "organization-workstream-tasks"},
		{"Afi paused my task and asks whether to continue", "organization-workstream-tasks"},
		{"is there a spending cap on a task Afi runs", "organization-workstream-tasks"},
		{"pressed start on a running task and nothing happened", "organization-workstream-tasks"},
		{"I pressed Start but the chat was busy", "organization-workstream-tasks"},
		{"how do I attach a file to a task", "organization-workstream-tasks"},
		{"drag a file onto a task", "organization-workstream-tasks"},
		{"which files does this task use", "organization-workstream-tasks"},
		{"open a canvas inside the task", "organization-workstream-tasks"},
		{"can a task have a checklist", "organization-workstream-tasks"},
		{"how do I add sub-tasks to a task", "organization-workstream-tasks"},
		{"does Afi attach the files it reads to the task", "organization-workstream-tasks"},
		{"attach a file to a comment on a task", "organization-workstream-tasks"},
		{"save what Afi wrote to the task", "organization-workstream-tasks"},
		{"what are the acceptance criteria of this task", "organization-workstream-tasks"},
		{"Afi said press keep on the decision but there is no keep button", "workstream-files"},
		{"can I get an earlier version of my document back", "workstream-files"},
		{"undo a change to my canvas and restore how it was yesterday", "workstream-files"},
		{"does add to library work when learning from chats is off", "workstream-files"},
		{"what does From your chats mean on a Library guide", "what-i-remember"},
		{"remove something the Library learned by itself from my chats", "what-i-remember"},
		{"why can't I stop someone else's task", "organization-workstream-tasks"},
		{"the task's owner is Everyone, who decides", "organization-workstream-tasks"},
		{"how do I tick a person task and what happens to tasks waiting on it", "organization-workstream-tasks"},
		{"how do I mention someone in a comment so they see it", "organization-workstream-tasks"},
		{"who handed this task to me", "organization-workstream-tasks"},
		{"ask another team's workstream to do something for me", "organization-workstream-tasks"},
		{"hand a task to someone else or move it to another workstream", "organization-workstream-tasks"},
		{"is a factory job a task in the workstream", "organization-workstream-tasks"},
		{"what does Start all do", "organization-workstream-tasks"},
		{"how do I go back to the task list after opening a task", "organization-workstream-tasks"},
		{"open a task in its own tab", "organization-workstream-tasks"},
		{"select several tasks with shift click and give them to Afi", "organization-workstream-tasks"},
		{"read tasks side by side with the arrow keys", "organization-workstream-tasks"},
		{"I sent a task back, what happens to the tasks waiting on it", "organization-workstream-tasks"},
		{"can afi act on my comment on a task", "organization-workstream-tasks"},
		{"where is the result of a task, can I read it without opening it", "organization-workstream-tasks"},
		{"what does checked against the request and 2 decisions mean", "organization-workstream-tasks"},
		{"can Claude Code make a canvas", "claude-code-provider"},
		{"does Claude Code see my codeaf skills", "claude-code-provider"},
		{"Claude Code's edits don't show as rows in the chat", "claude-code-provider"},
		{"can Claude Code propose a task", "claude-code-provider"},
		{"use my Claude plan with no API key", "claude-code-provider"},
		{"where is the token I pasted kept and for how long", "giving-a-password-or-token"},
		{"can the model see my password", "giving-a-password-or-token"},
		{"how do I sign in to the organization with Touch ID", "factory"},
		{"can I join the org with a passkey instead of a password", "factory"},
		{"how do I join an organization", "factory"},
		{"how do I join a factory from the desktop app", "factory"},
		{"where did Settings Factory go", "factory"},
		{"remove a passkey from my account", "factory"},
		{"can I make a job without a GitHub account", "factory"},
		{"can a factory job work on a repo on my laptop that isn't on GitHub", "factory"},
		{"how do I open a pull request from a job that ran on a local folder", "factory"},
		{"why does my local folder job wait in the queue without GitHub", "factory"},
		{"can the factory run a job on a folder without connecting GitHub", "factory"},
		{"I can't add a job to Backlog on the organization's repository", "factory"},
		{"which workstream does my new factory job go in", "factory"},
		{"what does Ask someone to give you edit on a workstream mean", "factory"},
		{"why is there no repository to pick when I add a job", "factory"},
		{"can I send a message to the chat running on my other computer", "desktop-sync"},
		{"queue a message for my other computer while its turn is working", "desktop-sync"},
		{"my message to the other computer was never delivered because it is offline", "desktop-sync"},
		{"message to my other computer didn't send, can't reach relay", "desktop-sync"},
		{"can my laptop watch or type into a chat that is running on my desktop", "desktop-sync"},
		{"does someone watching my chat from another computer stop it being closed when it goes idle", "desktop-sync"},
		{"I closed a chat on this desktop and my other computer says it closed", "desktop-sync"},
		{"my crew from the other computer shows as loose chats in the desktop", "desktop-sync"},
		{"can I continue a crew made on another computer here", "desktop-sync"},
		// C9: Windows shell questions must reach the self-contained Git Bash section.
		{"are factory steps sandboxed", "unattended-run-limits"},
		{"why did brew install fail in a factory step", "unattended-run-limits"},
		{"codeaf blocked this", "unattended-run-limits"},
		{"let a factory step use docker", "unattended-run-limits"},
		{"how do I allow more with jail.allow", "unattended-run-limits"},
		{"can codeaf exec read my ssh keys", "unattended-run-limits"},
		{"where does a step's GOCACHE go", "unattended-run-limits"},
		{"why do my commands fail on Windows", "running-commands-on-windows"},
		{"which bash does codeaf use on Windows", "running-commands-on-windows"},
		{"can codeaf use WSL", "running-commands-on-windows"},
		{"Git Bash", "running-commands-on-windows"},
		{"why did Defender block my command on Windows", "running-commands-on-windows"},
		{"Windows refused to start the shell access denied", "running-commands-on-windows"},
		{"Windows command line too long 32,767 characters", "running-commands-on-windows"},
		// R4 and R3 keep command routes and explicit-choice remedies reachable.
		{"gh api says not found on Windows", "running-commands-on-windows"},
		{"CODEAF_BASH does not exist", "running-commands-on-windows"},
		// Task placement must answer DESIGN contract 16 in the person's words.
		{"taskdoor empty frame when starting a task", "tasks-on-another-computer"},
		{"taskdoor a frame needs a type", "tasks-on-another-computer"},
		{"could not check your devices right now", "tasks-on-another-computer"},
		{"could not confirm this is my task computer", "tasks-on-another-computer"},
		{"the task copy could not be sent", "tasks-on-another-computer"},
		{"the task copy cell or head is not readable", "tasks-on-another-computer"},
		{"the task destination already contains files", "tasks-on-another-computer"},
		{"could not put the result in place earlier copy kept", "tasks-on-another-computer"},
		{"the sent task copy fingerprint is missing", "tasks-on-another-computer"},
		{"that task attempt id is not readable", "tasks-on-another-computer"},
		{"that task is already finished", "tasks-on-another-computer"},
		{"that task request is not readable", "tasks-on-another-computer"},
		{"the other computer no longer has this task answer", "tasks-on-another-computer"},
		{"the other computer sent an unreadable task event", "tasks-on-another-computer"},
		{"the task remote record cannot be saved here", "tasks-on-another-computer"},
		{"the task was interrupted before it left an answer", "tasks-on-another-computer"},
		{"could not record the task child", "tasks-on-another-computer"},
		{"the task saved event is too large", "tasks-on-another-computer"},
		{"this computer is already taking tasks", "tasks-on-another-computer"},
		{"can a task run on my other computer", "tasks-on-another-computer"},
		{"why a task appears before its copy is ready", "tasks-on-another-computer"},
		{"paired task computers are unavailable here", "tasks-on-another-computer"},
		{"run a task on my mac mini", "tasks-on-another-computer"},
		{"what does running on mean", "tasks-on-another-computer"},
		{"my other computer stopped answering", "tasks-on-another-computer"},
		{"run it here", "tasks-on-another-computer"},
		{"run tasks on", "tasks-on-another-computer"},
		{"codeaf serve --take-tasks takes tasks", "tasks-on-another-computer"},
		{"does plain codeaf serve take tasks", "tasks-on-another-computer"},
		{"when does the model get the computer argument", "tasks-on-another-computer"},
		{"why did my task run here instead", "tasks-on-another-computer"},
		{"send a task to my dev box", "a-dev-box-on-your-own-railway"},
		{"can this conversation start other tasks while one runs on another computer", "tasks-on-another-computer"},
		{"why didn't my task's changes show up in my folder", "how-tasks-run"},
		{"can I run codeaf on my own server", "a-dev-box-on-your-own-railway"},
		{"set up a dev box", "a-dev-box-on-your-own-railway"},
		{"always-on computer in the cloud", "a-dev-box-on-your-own-railway"},
		{"how do I remove my dev box", "a-dev-box-on-your-own-railway"},
		{"how much does a dev box cost", "a-dev-box-on-your-own-railway"},
		// R6/R7/R8/R15/R30 keep leadership, fallback and worker limits reachable.
		{"can my phone lead", "coordination-and-workers"},
		{"can my phone be the leader", "coordination-and-workers"},
		{"can my phone coordinate my computers", "coordination-and-workers"},
		// Your phone (internal/manual/chat/your-phone.md): connecting a phone,
		// starting a chat remotely, capabilities/limits, and lost/stolen removal.
		{"can I use codeaf on my phone", "your-phone"},
		{"start a chat on my other computer from my phone", "your-phone"},
		{"my phone was stolen", "your-phone"},
		{"what can my phone do", "your-phone"},
		{"how do I add a phone", "your-phone"},
		{"two phones have the same name how do I remove them all", "your-phone"},
		{"my phone no longer lists a chat after I restarted my computer", "your-phone"},
		{"a new chat with nothing typed is missing from my phone", "your-phone"},
		{"if I add my phone will my chats be shared between my computers", "your-phone"},
		{"does pairing a phone make my computer start syncing", "your-phone"},
		{"can I still start a chat from my phone when relay storage is off", "your-phone"},
		{"my phone cannot start a chat because relay storage is off", "your-phone"},
		{"why won't the app open while phone serve is running", "your-phone#Why won't the app open while phone serve is running"},
		{"what is cluster lead", "coordination-and-workers"},
		{"what does codeaf cluster lead do", "coordination-and-workers"},
		{"make this computer the leader", "coordination-and-workers"},
		{"what happens if my leader goes away", "coordination-and-workers"},
		{"my leading laptop went to sleep", "coordination-and-workers"},
		{"the leader computer was turned off", "coordination-and-workers"},
		{"what can a worker do", "coordination-and-workers"},
		{"can a worker approve pairing", "coordination-and-workers"},
		{"can a worker read all my chats", "coordination-and-workers"},
		// X11c: a chat stopped mid-turn by a quit waits for Continue; the page
		// that says so must be what these questions reach.
		{"my chat resumed by itself after I reopened the app and spent money", "running-from-the-terminal"},
		{"what does Interrupted Continue mean in a chat after quitting the app", "running-from-the-terminal"},
		{"the app closed unexpectedly mid reply, does it carry on", "running-from-the-terminal"},
		// R25/R29 keep older-client refusals and failed quit saves reachable.
		{"why can an older computer list chats but not continue a chat that is still running", "continuing-a-chat-on-another-computer"},
		{"what happens if the final save fails during quit", "continuing-a-chat-on-another-computer"},
		// #2070 keeps continue-here troubleshooting, duplicate Home rows and sync repair reachable.
		{"continue here does nothing", "continuing-a-chat-on-another-computer"},
		{"the same chat twice on Home", "home"},
		{"why do I see the same chat twice on Home", "home"},
		{"repair sync", "continuing-a-chat-on-another-computer"},
		{"how do I repair sync", "continuing-a-chat-on-another-computer"},
		// C29.4/C30.2/C31.5 must be reachable in the person's own words.
		{"can I rewind an old chat on my new laptop", "continuing-a-chat-on-another-computer"},
		{"I quit on my laptop and opened my desktop", "continuing-a-chat-on-another-computer"},
		{"do hand edited memories follow my paired computers", "what-i-remember"},
		// C15 makes the Linux limit and moved-folder corrections retrievable.
		{"why do commands fail on Ubuntu 24.04", "linux-workspace-limits"},
		{"what folder does the moved chat work in", "continuing-a-chat-on-another-computer"},
		{"I deleted the project folder and now continue here will not open the chat", "continuing-a-chat-on-another-computer"},
		{"could not check this computer's copy before continuing", "continuing-a-chat-on-another-computer"},
		// N4 reaches the Windows requirements in the asker's words.
		{"which bash does codeaf use on Windows", "running-commands-on-windows"},
		{"my commands fail on Windows when no bash was found", "running-commands-on-windows"},
		{"CODEAF_BASH does not exist", "running-commands-on-windows"},
		{"why does gh api say not found on Windows", "running-commands-on-windows"},
		{"can I run codeaf inside WSL on Windows", "running-commands-on-windows"},

		// Installer refusals must reach the page that explains both API attempts.
		{"installer says github api rate limit is used up", "running-from-the-terminal"},
		{"install script says GitHub rejected GITHUB_TOKEN bad credentials", "running-from-the-terminal"},
		{"curl install fails with 403 from github", "running-from-the-terminal"},
		{"why did the installer continue without my GH_TOKEN", "running-from-the-terminal"},

		// C12: Key troubleshooting must reach the self-contained restart section.
		{"I changed or unset my API key in the shell but codeaf still uses the old one", "starting-codeaf"},
		{"your key was not accepted for this model", "starting-codeaf"},
		{"codeaf ignores my OPENAI_API_KEY", "starting-codeaf"},
		{"I reconnected my key but my pinned model still will not start", "models-and-cost"},
		{"I added credit and the one model is still refused", "models-and-cost"},

		{"can a python chart you made show up in your answer without me editing markdown", "making-pictures-audio-and-video"},
		{"can I stop an image while it is still generating", "making-pictures-audio-and-video"},
		{"was the picture that failed still charged", "making-pictures-audio-and-video"},
		{"what can you do", "what-i-can-do"},
		{"my task had uncommitted edits when I moved the chat to another machine, are they lost", "home"},
		{"does a task's working copy come along when I continue a chat here", "home"},
		{"why does a wrapped help line stay under its key", "keys"},
		// The conversations view and its teams (conversations-and-teams.md).
		{"how do I see all my conversations at once", "conversations-and-teams"},
		{"what is the tabs dock under the message box", "conversations-and-teams"},
		// The product's own words for that view are the wall: `/wall`, `alt+v`
		// opens the wall. A person asks for it by that word.
		{"what is the conversations wall", "conversations-and-teams"},
		{"how do I open the wall", "conversations-and-teams"},
		{"what is the chats dock under the message box", "conversations-and-teams"},
		{"how do I group conversations into a team", "conversations-and-teams"},
		{"how do I switch teams from the tab strip", "conversations-and-teams"},
		{"does deleting a team close its conversations", "conversations-and-teams"},
		{"where are my teams saved", "conversations-and-teams"},
		{"do my teams show on my other computer?", "conversations-and-teams"},
		{"how do I turn on team sharing", "conversations-and-teams"},
		{"will deleting a team on my laptop delete it on my desktop?", "conversations-and-teams"},
		{"does Traffic sync between computers?", "conversations-and-teams"},
		{"do my crew settings follow me to my other computer?", "models-and-cost"},
		{"create an empty team and add several saved conversations", "teams-page"},
		{"how do I choose another manager before deleting its conversation", "teams-page"},
		{"where is the model name and working spinner on team cards", "teams-page"},
		{"previous and next page of recent interactions", "teams-page"},
		{"how deep can I nest subteams and collapse their cards", "teams-page"},
		{"how do I remove the team overlay with x in Chats", "conversations-and-teams"},
		{"does the All grid include saved conversations without open tabs", "conversations-and-teams"},
		{"how do I retry incomplete conversation deletion", "conversations-and-teams"},
		{"does conversation deletion forget saved memories", "conversations-and-teams"},
		{"why must I update an older client before editing memberships", "teams-page"},
		// The teams page (teams-page.md).
		{"how do I see all my teams and what waits on me", "teams-page"},
		{"does renaming a team update the message box", "teams-page"},
		{"how do I close a team", "teams-page"},
		{"will closing a sub-team stop its manager if that manager is also in the parent team", "teams-page"},
		{"the pane said the manager was open in another window", "teams-page"},
		{"how do I reopen a closed team", "teams-page"},
		{"why does my closed team say its report is not readable", "teams-page"},
		{"can a team cap be less than a cent", "team-questions-and-caps"},
		{"the wall said my team was not saved", "conversations-and-teams"},
		{"how long does my team have left to wrap up", "team-questions-and-caps"},
		{"does the conversations view show what each conversation spent", "conversations-and-teams"},
		{"where do I change one team's settings", "teams-page"},
		{"what does the ? 2 mark on a team mean", "teams-page"},
		// Nesting on the teams page (teams-page.md).
		{"how do I move a team inside another team", "teams-page"},
		{"can I drag a team onto another team", "teams-page"},
		{"how do I add a chat to another team from the teams page", "teams-page"},
		{"why is a team greyed out when I move a team", "teams-page"},
		{"how do I undo moving a team", "teams-page"},
		{"is a team move written to traffic", "teams-page"},
		{"what happens in traffic when I move a conversation between teams", "conversations-and-teams"},
		{"does the manager learn when a member moves to another team", "team-manager"},
		{"what does +4 idle mean on a team", "teams-page"},
		{"how do I mention a team or another conversation with @", "conversations-and-teams"},
		{"what does clicking a team name in a chat do", "conversations-and-teams"},
		{"where does a team link in a chat open", "teams-page"},
		// The team manager (team-manager.md).
		{"what can the team manager do", "team-manager"},
		{"can the manager answer a member's permission prompt", "team-manager"},
		{"how does a member post to the room", "team-manager"},
		{"does a directive wake an idle member", "team-manager"},
		{"why did my manager wake twice for one reply", "team-manager"},
		{"can a manager stop a member working in the background without a window", "team-manager"},
		{"what tools does a conversation lose when it stops being the manager", "team-manager"},
		// Questions, packets, caps and wrapping up (team-questions-and-caps.md).
		{"does a member's question go to the manager or to me", "team-questions-and-caps"},
		{"what is a decision packet", "team-questions-and-caps"},
		{"what happens when a team reaches its daily cap", "team-questions-and-caps"},
		{"what if codeaf cannot read today's team spending", "team-questions-and-caps"},
		{"do answered team questions survive packet file rotation", "team-questions-and-caps"},
		{"why did two windows both ask me about the team cap", "team-questions-and-caps"},
		{"how do I wrap up a team before closing it", "team-questions-and-caps"},
		{"what happens to a wrap-up when codeaf restarts", "team-questions-and-caps"},
		{"does a wrap-up keep going if I quit codeaf", "team-questions-and-caps"},
		{"what if the wrap-up report could not be sent", "team-questions-and-caps"},
		{"can a manager direct a member of another team", "team-manager"},
		{"can a manager start a sub-team", "team-manager"},
		{"what is the global manager", "team-manager"},
		{"how do two members of different teams settle a conflict", "team-manager"},
		{"who decides a conflict between two sub-teams", "team-manager"},
		{"what happens when auto-wake is off and the manager starts a member", "team-manager"},
		{"why is a member still asking after it crashed", "team-manager"},
		{"does it ask again if the handle model times out", "team-manager"},
		{"how does a member reply to a thread", "team-manager"},
		{"why is the traffic rail drawn as threads", "team-manager"},
		{"open a member's chat at the message it answered from the traffic", "team-manager"},
		// The one column (sidecol.go): the two words in a team chat, and the
		// band of what waits on the person above them.
		{"how do I switch between tasks and traffic in a manager chat", "team-manager"},
		{"what does Traffic 3 new mean in the column header", "team-manager"},
		{"who is a traffic row from and who is it to", "team-manager"},
		{"how old is a traffic row", "team-manager"},
		{"how old is a traffic row after a month", "team-manager"},
		{"what does pressing a traffic row open", "team-manager"},
		{"what does chats on the tab bar do", "places"},
		{"how do I get back to my conversation from a place", "places"},
		// The places sit on the top line. The chat strip is only inside a chat
		// (places.md, head.go).
		{"where did the places go", "places"},
		{"what does more on the top line do", "places"},
		{"why are my chat tabs showing on the home page", "places"},
		{"why is there no tab strip on the teams page", "places"},
		{"can you use my claude code skills", "skills-from-other-tools"},
		{"why is my claude code plugin skill missing", "skills-from-other-tools"},
		{"do codex skills work here", "skills-from-other-tools"},
		{"do skills work with memory off", "skills-from-other-tools"},
		{"two skills with the same name which one wins", "skills-from-other-tools"},
		{"why does a skill row say it cannot be attached", "putting-a-skill-in-front"},
		{"my message with a picture did not carry the skill I attached", "putting-a-skill-in-front"},
		{"out of credits", "openrouter-credits"},
		{"only free models", "openrouter-credits"},
		{"it worked and then stopped", "openrouter-credits"},
		{"why is my model a free one", "openrouter-credits"},
		{"low on credits warning", "openrouter-credits"},
		{"setup only shows free models", "openrouter-credits"},
		{"my openrouter key has expired", "openrouter-credits"},
		{"api key expired warning", "openrouter-credits"},
		// The anonymous usage counts, asked the two ways people ask: whether
		// anything is collected, and how to stop it.
		{"does codeaf collect data about me", "running-from-the-terminal"},
		{"turn off telemetry", "running-from-the-terminal"},
		{"can I click on the setup screen", "getting-started"},
		{"can I use my own deepseek key", "services"},
		{"how do I connect glm", "services"},
		{"how do I add an api key for another provider", "services"},
		{"why can't it make pictures any more", "services"},
		{"how do I remove a key", "services"},
		{"can I use ollama", "services"},
		{"I can't select my ollama model that ends in latest", "services"},
		{"why does my ollama model show without latest", "services"},
		{"my local model keeps timing out", "services"},
		{"ollama gives up after 2 minutes", "services"},
		{"how do I make codeaf wait longer for a slow model", "services"},
		{"what does the patience setting do", "settings"},
		{"does z-ai use my coding plan first", "services"},
		{"why is my service called z-ai-direct", "services"},
		{"do I need an openrouter key if I connected z.ai", "services"},
		{"why did my model change after I connected z.ai", "services"},
		{"what model does codeaf use after I connect a provider", "services"},
		{"I only have a zhipu key can I use codeaf", "services"},
		{"what happens when my plan runs out", "services"},
		{"will it spend pay as you go automatically", "services"},
		{"why are only four glm models listed", "services"},
		{"is codeaf supported by zhipu", "services"},
		{"how do I reconnect a model provider", "services"},
		{"I exported the model provider key after the engine started", "services"},
		{"why does /connect say connections are unavailable", "accounts"},
		{"connect says unavailable on my own machine", "accounts"},
		{"credentials.json is damaged but where are my models", "accounts"},
		// The questions object, asked the
		// six ways somebody meets it: the shapes, the clock, the record, the
		// refusals, answering from elsewhere, and what is not built.
		{"what kinds of questions does it ask me", "questions"},
		{"does a question ever time out", "questions"},
		{"where are my answers saved", "questions"},
		{"why did it refuse to ask me something", "questions"},
		{"can I answer a question from another window", "questions"},
		{"it asked me the same thing twice", "questions"},
		{"why did it not ask me", "questions"},
		{"it went ahead by itself", "questions"},
		{"make it ask me every time", "questions"},
		{"it assumed something wrong", "questions"},
		// An answer is a message now, and the
		// three things that fall out of it are asked in the words somebody
		// reaches for: the work going on around a question, changing their mind
		// afterwards, and a clock that went with the recommendation.
		{"can you keep working while I decide", "questions"},
		{"can I change my answer", "questions"},
		{"why did it go with the recommended answer", "questions"},
		// And the two a person asks the moment they regret a yes: one about the
		// permission itself, one about the key that hands it back.
		{"how do I take back a permission I allowed", "permissions"},
		{"how do I stop the countdown on a question", "questions"},
		// The two marks a question can open with that are NOT the amber `?`, and
		// the countdown that goes with one of them. Somebody meeting either has
		// no name for it and describes the shape, so both are asked that way.
		{"what is the squiggly line at the start of a card", "questions"},
		{"why does a card say goes on in 9s", "questions"},
		// And the receipt on a window too narrow for it, asked by somebody who
		// has just noticed half of their own sentence is not on the line.
		{"the decided line is missing what I typed", "questions"},
		// The block (the design notes, internal/tui3's
		// question.go), asked the five ways somebody meets it: putting one off,
		// finding it again, what happened when nobody pressed anything, taking
		// an approval back, and making the asking stop.
		{"how do I answer later", "questions"},
		{"it asked me something and I pressed esc", "questions"},
		{"why did it decide by itself", "questions"},
		{"undo what I just approved", "questions"},
		{"stop asking me about rm", "questions"},
		// And the room form: the page a question opens into, and the
		// nine things a person does on it. Each one is asked in the words
		// somebody would actually type rather than in the key's own name.
		{"can I open a question up to read it properly", "questions"},
		// Option comparisons, in the asker's own words: the conversation asked for
		// exactly these sentences (2026-09-11) and each one is a person
		// describing the drawing rather than naming a key.
		{"show me the options side by side", "questions"},
		{"open it bigger", "questions"},
		{"what does each option look like", "questions"},
		{"compare the options it gave me", "questions"},
		{"how do I comment on one option", "questions"},
		{"ask it something before I decide", "questions"},
		{"how do I fill in the blanks it gave me", "questions"},
		{"how do I pick several answers at once", "questions"},
		{"it is asking me this or that over and over", "questions"},
		{"can I just let it decide", "questions"},
		{"stop asking me this kind of thing", "questions"},
		{"none of the answers it offered are right", "questions"},
		// Reach (the design notes PRESENCE-AWARE DELIVERY,
		// ONE STEP ONE PANEL, WITHDRAWN WITH A REASON and FIRST ANSWER WINS), asked the way somebody meets each of them: answering somewhere
		// else, coming back to a window nobody was at, a pile of them arriving
		// together, one vanishing, two windows racing, and the setting that
		// governs the whole thing.
		{"how do I answer from home", "questions"},
		// The proof wave: four sentences somebody says at the screen when what
		// the wave built does not reach them. Each is a limit the corpus now
		// states rather than a thing they have to find out by pressing.
		{"I pressed the key on the home row and nothing happened", "questions"},
		{"why is there no question when I run codeaf normally", "questions"},
		{"it printed asked with nobody to ask", "questions"},
		{"there is no undo on the line saying what it did", "questions"},
		{"it asked while I was away", "questions"},
		{"why did several questions arrive at once", "questions"},
		{"answer a whole batch of questions at once", "questions"},
		{"same answer for all of these", "questions"},
		// Several questions from one step are tabs with a review, asked the ways somebody meets them: moving
		// between them, sending them together, and a batch of approvals.
		{"go back to the previous question", "questions"},
		{"answer them all at once", "questions"},
		{"it asked me three questions as tabs", "questions"},
		{"how do I send all my answers", "questions"},
		{"approve all of these", "permissions"},
		{"allow all the reads at once", "permissions"},
		{"deny all of them", "permissions"},
		{"the question disappeared", "questions"},
		{"a question vanished without me answering", "questions"},
		{"I typed a sentence instead of pressing a key and the question disappeared", "questions"},
		{"can I answer a question in my own words instead of picking one", "questions"},
		{"the other window answered it", "questions"},
		{"two windows answered at the same time", "questions"},
		{"what does /autonomy do", "questions"},
		{"stop it deciding things while I am away", "questions"},
		{"why is there a countdown on this question", "questions"},
		{"what does your rule mean on a question", "questions"},
		{"can I answer a question over --host", "questions"},
		{"the engine did not answer in time", "questions"},
		{"the answer I pressed was refused", "questions"},
		// The hole on a CARD rather than on a page, which is where the task
		// proposal's model shortlist went. People ask about the arrows and about
		// whether moving one is an answer.
		{"what do the arrows do on the question above my box", "questions"},
		{"does changing the hole answer the question", "questions"},
		// AND THE APPROVAL QUESTION AS IT IS DRAWN NOW that it is that block
		// (internal/tui3's consent.go), asked the four ways somebody meets the
		// keys that moved: the digits, the key that used to deny, the shape of
		// the question on a small screen, and the widening yes.
		{"what key allows a command now", "permissions"},
		{"I pressed esc on the allow question and nothing happened", "permissions"},
		{"the allow question turned into a card on my narrow terminal", "permissions"},
		{"what does always this command write down", "permissions"},
		// AND THE MARK codeaf LEAVES ON WORK IT DID FOR YOU, asked the five ways
		// somebody meets it: reading their own git log, reading a pull request
		// they did not write the last line of, looking up a name they have never
		// seen, and wanting it gone.
		{"why is there a co-author on my commit", "permissions"},
		{"does codeaf sign my commits", "permissions"},
		{"does the task sign the commits it makes itself", "permissions"},
		{"why does my commit from codeaf do have a co-author line", "permissions"},
		{"who is agentfield-bot", "permissions"},
		{"what is the drafted with line at the bottom of my pull request", "permissions"},
		{"stop adding a co-author trailer to my commits", "permissions"},
		{"does it sign every comment it leaves on my pull request", "permissions"},
		{"what is the small drafted with line under its comment", "permissions"},
		// Attribution can be turned off with the attribution row or
		// CODEAF_ATTRIBUTION=off, and a task landed on the worker harness, the
		// belt tasks run on by default, names no model.
		{"I turned attribution off before, why are my commits signed again", "permissions"},
		{"how do I remove Co-Authored-By CodeAF from my commits", "permissions"},
		{"turn off attribution", "permissions"},
		{"stop codeaf signing my commits", "permissions"},
		{"remove the drafted with CodeAF footer from my pull requests", "permissions"},
		{"can I disable the Assisted-by trailer", "permissions"},
		{"what does CODEAF_ATTRIBUTION do", "permissions"},
		{"why does the commit my task landed not name the model", "permissions"},
		// AND THE TASK PROPOSAL AS IT IS DRAWN NOW that it is that block too
		// (internal/tui3's task.go), asked the four ways somebody meets the
		// keys that moved: the answers row that replaced the chips, the typed
		// `no` that used to decline and now corrects, and the model shortlist,
		// which is a hole in a sentence walked with the arrows rather than a
		// row of chips answered with the digits.
		// THE FRESH-INSTALL CHECK (2026-09-25) asked three things a new user asks
		// in their own words, and the chat answered from the wrong pages: the
		// per-task `/model` and never `/crew pin worker`; "your code goes to the
		// provider and nowhere else", which leaves out the crew's fall onto free
		// routes that may log prompts; and a model answer that never named the
		// crew or what a task costs.
		{"how do I change the model the task worker uses?", "models-and-cost"},
		{"is my code sent anywhere that logs it?", "models-and-cost"},
		{"why does my openrouter activity say codeaf dev instead of agentfield ai", "models-and-cost"},
		{"which model are you using and what does a task cost?", "models-and-cost"},
		// F-20 (workstreams-v5 live run): background seats follow the chosen
		// model, and a person billed for models they never picked asks this.
		{"which model names my chats and builds the library in the background?", "models-and-cost"},
		{"why do memory calls keep running after I stop chatting?", "models-and-cost"},
		{"when does the library build from my chats?", "models-and-cost"},
		{"why is my spending showing gemini when I picked deepseek", "models-and-cost"},
		{"how do I say no to a task it wants to start", "tasks"},
		{"I typed no to the task and it started anyway", "tasks"},
		{"where did the model chips on the proposal go", "tasks"},
		{"change which model a task runs on before it starts", "tasks"},
		// The wire (the design notes, internal/remote's
		// questionlane.go). Somebody who has just met a question that did not
		// appear asks about the ROAD, in the words the road is spelled in on
		// each of them, and about the page that reads another conversation.
		{"do questions work over the session host", "questions"},
		{"the question never appeared over --host", "questions"},
		{"can I answer a question on another machine", "questions"},
		{"a question was raised while nothing was attached", "questions"},
		{"why can I not answer the question on this task page", "questions"},
		{"how do I group chats", "collections"},
		{"where do I file a task", "collections"},
		// Two codeaf commands on one collections database: the words somebody
		// types after they have seen the refusal, not the words it is written in.
		{"collections database is locked", "collections"},
		{"two codeaf commands writing collections at the same time", "collections"},
		// THE MANUAL'S PERSON-FACING TRUTHS, asked in the words that exposed
		// stale claims about the switcher, approvals, and remote build versions.
		{"what does ctrl+w do on the switcher", "keys"},
		{"which tools never ask me for approval", "permissions"},
		{"the remote machine says its protocol does not match", "running-on-another-machine"},
		// A DROPPED CONNECTION, asked without assuming whether the ordinary model
		// request or a second --host connection is the one that went away.
		{"my wifi died in the middle of a reply", "when-the-connection-drops"},
		// THE FOLDER PREVIEW AND ITS BOUND, asked the way somebody meets each one:
		// before attaching a file, and after a very large directory stops short.
		{"how do I preview a file before attaching it", "choosing-a-folder"},
		{"what happens when a folder is too big to show every file", "choosing-a-folder"},
		// THE CHAT STRIP ON A SMALL OR CROWDED FRAME. These words distinguish it
		// from the seven-place bar and make the terminal floor discoverable.
		{"scroll the tab bar", "screen"},
		{"why did my tabs disappear on a small terminal", "screen"},
		// SAVED CONVERSATION IDENTITIES, asked for the two bounds the pages owe:
		// how long a generated name is and where a command-line id comes from.
		{"how long can a conversation name be", "sessions-and-rewind"},
		{"where do I get a conversation id", "collections"},
		// Lanes behind a base of the person's own: the question the hostname gate
		// (issue #373) used to answer wrongly, in the three ways it gets asked.
		{"do lanes work with a custom base url", "lanes"},
		{"CODEAF_BASE_URL proxy no lanes", "lanes"},
		{"self-hosted router endpoints page", "lanes"},
		// The model-call log: the file every outbound call writes a line to.
		// Both spellings people actually use — one asks for the file, the other
		// asks what was on the wire.
		// THE PERSON'S WORD ON A REQUEST ALREADY OUT. Somebody asking this has
		// just pressed a model while something was running and wants to know
		// whether they have to wait; they ask about "now", about "in the middle",
		// and about the room's own two sentences.
		// THE COLUMNS ON THE MODEL LIST, asked in the words somebody uses with
		// the list open in front of them. The two modality columns are asked as
		// the words on the row, because that is how they are met: a person
		// reads `image, audio` off a row and wants to know which side of the
		// model it is talking about.
		{"what does inputs mean on the model list", "models-and-cost"},
		{"what do image audio and video mean on a model row", "models-and-cost"},
		{"what does file mean under inputs", "models-and-cost"},
		{"why does every model say text under inputs", "models-and-cost"},
		{"why is there no outputs column in the model picker", "models-and-cost"},
		// AND THE VOCABULARY THAT WENT AWAY, asked by somebody whose memory of
		// the row is older than the change — which is most people, for a while.
		{"what happened to sees and draws on the model rows", "models-and-cost"},
		{"the model row used to say sees hears watches", "models-and-cost"},
		{"the model row used to say reads and makes", "models-and-cost"},
		{"what are the columns in the model picker", "models-and-cost"},
		{"what does in/M and out/M mean on the model list", "models-and-cost"},
		// AND WHAT THE FILTER BOX WILL NOT DO. These are asked by two different
		// people: one who never knew the box took a query language and is simply
		// hoping it does, and one who used the old terms and is looking for the
		// keystrokes that stopped working. Both have to land on the section that
		// says no and names the columns to read instead — a person who types
		// `$<0.3`, gets an empty list and finds nothing on the subject concludes
		// the catalog has no cheap models in it.
		{"can I filter the model list by price", "models-and-cost"},
		{"how do I find the cheapest model", "models-and-cost"},
		{"how do I search models by speed", "models-and-cost"},
		{"filter models that support tools", "models-and-cost"},
		{"why does typing $<0.3 in the model picker find nothing", "models-and-cost"},
		{"typing cheap in the model list stopped sorting it", "models-and-cost"},
		{"what happened to the model picker filter grammar", "models-and-cost"},
		{"can I type fast in the model filter to sort by speed", "models-and-cost"},
		// AND THE ARROW KEYS' TWO JOBS, asked by somebody whose press went to the
		// wrong one. They do not know there is a timer; they know the left arrow
		// moved their cursor when they wanted to leave the providers, or closed
		// the providers when they wanted to fix a typo. Both askings have to land
		// on the page that says what breaks the tie.
		{"why does the left arrow move my cursor instead of closing the providers", "models-and-cost"},
		{"left and right arrows do the wrong thing in the model picker", "models-and-cost"},
		{"how do I get back to editing the filter after the arrows started navigating", "models-and-cost"},
		// AND THE SORT, asked by somebody who wants the thing the old filter words
		// used to do and by somebody who pressed the key and wants to know what the
		// arrow in the heading means.
		{"how do I sort the model list by price", "models-and-cost"},
		{"sort models by context window", "models-and-cost"},
		{"what does the arrow in the model picker heading mean", "models-and-cost"},
		{"can I order the model list cheapest first", "models-and-cost"},
		{"alt+s in the model picker", "models-and-cost"},
		{"can I change the model while it is replying", "models-and-cost"},
		{"does switching the model take effect now or later", "models-and-cost"},
		{"I changed the model in the middle of an answer", "models-and-cost"},
		{"what does switching now mean", "models-and-cost"},
		// AND WHETHER THE MODEL IS THE ONLY WORD THAT LANDS. Somebody watching a
		// stuck step types `continue` before they think about the picker; the
		// answer is that it is the same rule on the same clock, and it lives
		// beside the model sentence because that is where they will be looking.
		{"I typed continue into a task and nothing happened", "tasks"},
		{"does typing into a running task reach it straight away", "tasks"},
		// And the one the code's own comment used to get wrong: thinking on the
		// screen is something you have read.
		{"the model is showing its thinking, can I still switch", "models-and-cost"},
		{"where are the logs", "models-and-cost"},
		// AND THE ROW THE PERSON'S OWN WORD WRITES. Somebody reading a long step
		// back hits this line and has to be able to tell it from a failure.
		{"let go of because you chose another model", "models-and-cost"},
		{"what did you send the model", "models-and-cost"},
		// And the row that is short of a figure: the note names the number it
		// left out, which is the first thing somebody greps for when a line has
		// a sentence where a cost should be.
		{"why is cost_s missing on a call log row", "models-and-cost"},
		// And the money on a headless run's last line, asked both ways people
		// meet it: reading the figure, and finding it beside the call log.
		{"what does the total at the end of codeaf do include", "models-and-cost"},
		{"why is the printed cost different from the call log", "models-and-cost"},
		// THE ONE SEND THAT IS NOT IN THE MONEY FIGURES, asked the three ways
		// somebody meets it: noticing the sending, doubting the total, and
		// looking for the switch. A capability that spends without appearing in
		// /cost has to be findable from a person's own suspicion, or the only
		// place it exists is the code.
		{"does codeaf send anything while I am typing", "models-and-cost"},
		{"my provider bill is higher than what /cost says", "models-and-cost"},
		{"how do I stop codeaf sending requests I did not ask for", "models-and-cost"},
		// A refused headless run names the project it worked in, asked in the two
		// ways somebody meets an empty file list after spending time and money.
		{"the run finished and my directory is empty where did the work go", "running-from-the-terminal"},
		{"codeaf do spent money and wrote no files", "running-from-the-terminal"},
		// A headless run the machine holds (#1410's review): it used to wait in
		// silence until its --timeout, and the person asking has only stderr.
		{"codeaf do is waiting and nothing happens", "running-from-the-terminal"},
		{"why did codeaf do exit 124 without starting anything", "running-from-the-terminal"},
		// And the reader itself: a person with a log in front of them wants one
		// call out of it, or wants the rows a program can read.
		{"find one call in the log", "models-and-cost"},
		{"show me the raw rows", "models-and-cost"},
		{"filter codeaf logs by model", "models-and-cost"},
		{"open a call's body", "models-and-cost"},
		// And what a line's two token figures are. Somebody reading a bill or
		// a context size asks for "tokens", never for "in" and "out", so the
		// asker's word is what the heading has to carry.
		{"how many tokens did that call use", "models-and-cost"},
		// THE DEBUG RECORD, asked the four ways somebody arrives at it: wanting
		// the record, wanting the switch, hunting the folder afterwards, and
		// bringing the word every other program taught them for it.
		{"how do I see what happened", "debug-record"},
		{"how do I turn on the debug log", "debug-record"},
		{"where is the debug record", "debug-record"},
		{"turn on logging", "debug-record"},
		{"what does /debug do", "debug-record"},
		// And the OTHER log, which is a different question with the same word in
		// it: where the running program writes its own warnings and recovered
		// faults, on every door rather than only the one that starts a session
		// here (#404).
		{"where does codeaf write its log file", "starting-codeaf"},
		{"what is chat.log", "starting-codeaf"},
		// The background checks this asked about are automations now, and
		// `/status` over a connection reads the far machine's.
		{"does status show background checks on the remote machine", "automations"},
		// The ↻ line, asked the way somebody meets it: they saw a piece of work
		// go round again and want the sentence that says what ended it.
		{"why was my work picked up again", "adaptive-runs"},
		{"whose model context window is used over host", "models-and-cost"},
		// The lean profile, asked the two ways it is met: somebody on a local
		// model wondering why the answer got worse, and somebody on an
		// open-weight model wondering whether they are being given the small
		// version. The second is the one the ruling of 2026-09-10 turned around.
		{"why does my local model get fewer tools", "models-and-cost"},
		{"when does codeaf use the lean profile", "models-and-cost"},
		{"is deepseek given a shorter page than claude", "models-and-cost"},
		{"does an open weight model get the lean prompt", "models-and-cost"},
		// And the row that chooses it by hand, asked the way somebody who has
		// just seen it in /settings would ask, and the way somebody who wants
		// the effect but not the word would.
		{"what is the prompt profile setting", "models-and-cost"},
		{"how do I make codeaf send a shorter prompt", "models-and-cost"},
		{"can I turn the lean profile on myself", "models-and-cost"},
		{"can you read a pdf file", "what-i-can-do"},
		{"can you search the web", "what-i-can-do"},
		{"which search engine answered?", "what-i-can-do"},
		{"I set a search key and nothing changed", "what-i-can-do"},
		{"do you remember me between conversations", "what-i-can-do"},
		// A finished task's room after codeaf was closed and opened again: the
		// blank page people met, asked the three ways they meet it.
		{"task page is empty", "task-rooms-after-restart"},
		{"a saved task asks me to accept a different task with the same number", "task-rooms-after-restart"},
		{"I handed a review to the chat why does it still need me", "task-rooms-after-restart"},
		{"the run is paused but its tasks are still working", "adaptive-runs"},
		{"task finished but no chat shown", "task-rooms-after-restart"},
		{"see what a task did after restarting", "task-rooms-after-restart"},
		// And the same blank met from INSIDE a row that was never a task at all —
		// a background job, which has a log where a task has a transcript. This is
		// the way the defect was actually reported: "inside a task I cannot see
		// the chat session or the output".
		{"inside a task I cannot see the chat session or the output", "task-rooms-after-restart"},
		{"why is the task page hidden", "task-rooms-after-restart"},
		// And the same blank met on a task that has NOT finished — the queued one,
		// and the one opened the instant it was started. It is the same sentence a
		// person says about it, so it has to reach a page that names the line the
		// screen is actually showing them.
		{"I clicked on the task and there is nothing there at all", "task-rooms-after-restart"},
		{"nothing on this page yet", "reading-a-task-page"},
		// Escape pressed on a turn that keeps going, asked the three ways people
		// say it: the key that seemed to do nothing, how long the wait lasts, and
		// what happens when it will not let go.
		{"I pressed escape and it is still running", "keys"},
		{"how long does stop take", "keys"},
		{"what happens if it will not stop", "keys"},
		{"what happens if I kill the codeaf process", "keys"},
		{"I closed the terminal window while a task was running", "keys"},
		{"does kill -INT stop my tasks", "keys"},
		// A machine that refused the work, asked in the word the screen puts on
		// the row: the provider named in the refusal, the model nothing will
		// serve, and why that word is not the one for slow.
		{"it says coreweave refused", "models-and-cost"},
		{"a machine will not serve my model", "lanes"},
		// And the refusal that is about no machine at all, asked in the router's
		// own sentence and in the words somebody reaches for after reading it.
		{"all providers have been ignored", "lanes"},
		{"I switched off some providers in my openrouter account", "lanes"},
		{"does codeaf know which hosts my account has turned off", "lanes"},
		{"why did every provider get ignored", "lanes"},
		{"why does it say refused instead of slow", "models-and-cost"},
		{"why does it say paid model training violation", "models-and-cost"},
		{"what does guardrail restrictions and data policy mean", "models-and-cost"},
		{"0 endpoints out of 1 requested", "models-and-cost"},
		// The switcher, asked in the words people bring to it: the gesture they
		// already know from every other program, the thing they are looking for,
		// and the two spellings of the key.
		{"alt tab between conversations", "keys"},
		{"switch chats without pressing enter", "keys"},
		{"ctrl+k switched me right away how do I stop that", "keys"},
		{"it goes when I stop pressing", "keys"},
		{"switch between my open chats", "keys"},
		{"is there a conversation switcher", "keys"},
		{"how do I get to my other conversation without going home", "keys"},
		{"what does ctrl+k do", "keys"},
		{"what does alt+k do", "keys"},
		// AND THE SPELLING ITSELF, asked the way somebody looking at the screen
		// asks it: they can see `opt+` and the manual is full of `alt+`, or they
		// expected the ⌥ symbol their other Mac apps draw.
		{"why does it say opt instead of the option symbol", "screen"},
		{"is opt the same as alt", "screen"},
		// AND THE CHORD THAT MOVED, ASKED BOTH WAYS ROUND. Somebody whose hands
		// know the old key presses it and watches half a line disappear; somebody
		// who read that the switcher exists goes looking for the key. Both have to
		// land on the page that explains the trade, and the second pair is the Mac
		// question that follows immediately after: the chord types a character.
		{"ctrl+k does not open the switcher any more", "keys"},
		{"why did ctrl+k delete the rest of my line", "keys"},
		{"how do I delete to the end of the line", "keys"},
		{"what key opens the conversation switcher now", "keys"},
		{"alt+k types a character instead of switching", "keys"},
		{"why does ctrl+tab do nothing", "keys"},
		{"what did my other chats do while I was away", "keys"},
		// AND THE CHORD THAT MOVED. ctrl+t is the new tab now and the task roster
		// answers alt+t, so both are asked the way a person meets the change: they
		// press the key they have always pressed and get a page they did not
		// expect, or they go looking for the roster's key and cannot find it.
		{"what does ctrl+t do", "keys"},
		{"ctrl+t used to open the task roster and now it does not", "keys"},
		{"which key gives the keyboard to the task roster", "keys"},
		// AND THE `+` BESIDE THE TABS, asked the way somebody meets it: they see a
		// control they know from a browser and want to know what it costs, they
		// pressed it and want out, and they are worried about the message they had
		// half written when they pressed it.
		{"what does the plus next to the tabs do", "screen"},
		{"start a new chat", "screen"},
		{"how do I get out of the new chat page", "screen"},
		{"does opening a new chat close the one I am in", "screen"},
		{"I pressed plus and lost my draft", "screen"},
		{"new chat page recent conversations", "screen"},
		// AND THE WORD A TAB WEARS BEFORE THE CONVERSATION HAS EARNED A NAME. The
		// name arrives by itself a moment after the first reply, so the three ways
		// this is asked are all really one question about timing: what the word
		// means, when it goes away, and whether the person is supposed to do
		// something about it.
		{"why does my tab say Untitled", "screen"},
		{"when does a chat get its name", "screen"},
		{"how do I rename this conversation", "screen"},
		// AND THE MARK A TAB CAN WEAR, asked as a symbol nobody has a name for and
		// as the worry underneath it.
		{"what is the question mark on my tab", "screen"},
		{"why does one of my tabs have a half circle on it", "screen"},
		{"which tab is waiting on me", "screen"},
		// AND THE TERMINAL'S OWN TAB, OUTSIDE THE FRAME, asked by somebody who
		// saw it change — or saw the program's path there instead of a name.
		{"what does the terminal tab say", "screen"},
		{"why does my terminal title change", "screen"},
		{"my terminal tab just shows the path to codeaf", "screen"},
		// And the tasks page's tree, asked by somebody looking at a page that is
		// hiding rows from them on purpose.
		{"where did the workers go on the task page", "tasks"},
		{"what does +3 under mean", "tasks"},
		{"expand a task to see what ran under it", "tasks"},
		// AND WHAT AN OPENED LANDING CARD HOLDS, asked the four ways somebody
		// arrives at it: wanting the writing back, meeting a card that says done
		// over a branch that never merged, finding the answer cut off, and
		// wondering why the price and the model moved onto one row.
		{"where is the story my task wrote", "tasks"},
		{"the card says done but nothing merged", "tasks"},
		{"my task's answer stops halfway, where is the rest", "tasks"},
		{"why is the task answer in asterisks", "tasks"},
		{"how do I undo my last message", "sessions-and-rewind"},
		{"does rewind undo my files", "sessions-and-rewind"},
		{"can I open two terminals in the same folder", "sessions-and-rewind"},
		// The defect this build ended, asked the way somebody meets it: they
		// opened a second terminal and were handed a conversation that was not
		// the one they came back for.
		{"I opened codeaf in a second terminal and it started a new conversation", "sessions-and-rewind"},
		{"why did it start a new conversation", "sessions-and-rewind"},
		{"codeaf started a new conversation instead of the one that was running", "sessions-and-rewind"},
		// And the same person's actual want, said the way they want it: not two
		// windows on one chat, but this chat, here, now.
		{"continue this chat in another terminal", "sessions-and-rewind"},
		{"where are my conversations saved", "sessions-and-rewind"},
		// A secret that reached a tool result, asked the two ways it is asked:
		// before it happens, by somebody deciding whether to trust the thing, and
		// after it happens, by somebody who has just watched a token go past.
		{"does codeaf save my API keys", "sessions-and-rewind"},
		{"I printed a token, is it in the transcript", "sessions-and-rewind"},
		{"if a task prints a token is it saved", "sessions-and-rewind"},
		{"why is my session called name this session in 8 words", "sessions-and-rewind"},
		{"what slash commands are there", "commands"},
		{"how do I export this conversation", "commands"},
		// THE FOLDER PICKER, asked in the four vocabularies people bring to it.
		// "folder" is the word most people say, "directory" is what a terminal
		// person says, "repo" is what somebody with several checkouts says, and
		// the fourth is the ask underneath all three — which the page has to
		// answer honestly: the conversation comes to be ABOUT the folder, and
		// where it is STANDING does not move.
		{"how do I choose a folder", "choosing-a-folder"},
		{"pick a directory", "choosing-a-folder"},
		{"work on a different repo in this chat", "choosing-a-folder"},
		{"open another project", "choosing-a-folder"},
		{"can I attach a folder", "choosing-a-folder"},
		// AND THE SAME ASK IN THE WORDS OF SOMEBODY WHO BELIEVES IT IS IMPOSSIBLE.
		// Every one of these used to be answered "no, start another conversation"
		// by a page that was right when it was written and is not any more, so
		// each is here to hold the corrected answer in place.
		{"work on two projects in one chat", "choosing-a-folder"},
		{"how do I switch folders", "choosing-a-folder"},
		{"can you see my other repo", "choosing-a-folder"},
		{"do I have to start a new conversation for another project", "choosing-a-folder"},
		{"which folders is this conversation about", "choosing-a-folder"},
		{"how do I change directory", "choosing-a-folder"},
		// AND THE OTHER END OF IT, asked the way somebody asks when the folder
		// they are looking at has not moved. "where did my changes go" is the
		// first question; "merge what you did" and "land the work" are the two
		// verbs people reach for next; and the fourth is the fear underneath all
		// three, which the page answers by saying nothing reached the folder at
		// all until they said so.
		{"where did my changes go", "choosing-a-folder"},
		{"merge what you did into my folder", "choosing-a-folder"},
		// /project split off from /folder on 2026-09-22: the person setting one,
		// the person who typed /folder on home the old way, and the person who
		// tried /project in a conversation.
		{"how do I set the project on home", "choosing-a-folder"},
		{"which folder will my next conversation open in", "choosing-a-folder"},
		{"what happened to /folder on the home screen", "choosing-a-folder"},
		{"put the changes into the folder", "choosing-a-folder"},
		{"you changed my files?", "choosing-a-folder"},
		{"undo what you did to my folder", "choosing-a-folder"},
		{"work in that folder directly", "choosing-a-folder"},
		{"what does ctrl+b do", "keys"},
		// ctrl+b on home, asked by the person who pressed it there and saw
		// nothing, and by the one who wants a title off the list.
		{"ctrl+b on home does nothing", "keys"},
		{"can I copy text off the home screen", "keys"},
		// Copy mode, asked by somebody who wants to get words off the screen.
		// It was taken out on 2026-09-22 and put back on 2026-09-23 — the user
		// wanted the feature kept and only its tip dropped — so these have to
		// reach the pages that describe it working.
		{"how do I copy text out of the conversation", "keys"},
		{"is there a copy mode", "keys"},
		{"what does /copy do", "commands"},
		// The cross on a tip row, asked by somebody who pressed it and watched
		// the row answer with a different sentence.
		{"what does the x on the hint row do", "hints-and-tips"},
		// The spell-it-out gesture, asked the three ways people meet it: wanting
		// it, seeing the hint and not knowing what it is, and being unhappy about
		// what came back.
		{"can you make my prompt better", "keys"},
		{"what does spell it out mean", "keys"},
		{"it added details I didn't ask for", "keys"},
		{"how do I attach a screenshot", "keys"},
		{"why did my paste turn into a tag", "attaching-files"},
		{"does the model see my whole paste or just the tag", "attaching-files"},
		{"the model says it cannot see what I pasted", "attaching-files"},
		{"how much text becomes a paste chip", "attaching-files"},
		{"how do I edit what I pasted", "attaching-files"},
		{"how do I stop it mid answer", "keys"},
		// BARGE-IN, asked the four ways people meet it: wanting to correct a
		// running answer, seeing the chord in the hint slot and not knowing what
		// it is, pressing it and finding nothing happened, and asking whether the
		// key that used to do nothing does something now.
		{"how do I interrupt it and say something else", "keys"},
		{"stop it and tell it something different at the same time", "keys"},
		{"what does shift+enter do", "keys"},
		{"shift enter does nothing for me", "keys"},
		// THE SPLICE, asked the five ways people meet it: wanting to correct a
		// running answer WITHOUT paying to stop it, reaching for the chord by
		// name, meeting the arrow on the waiting message's own dim line, and
		// finding out what happened when the answer finished first.
		{"how do I correct it without stopping it", "keys"},
		{"send a message into the running answer", "keys"},
		{"what does cmd+enter do", "keys"},
		{"what does steers it in mean", "keys"},
		{"my message went in too late", "keys"},
		// A waiting message survives navigation as structured input, asked both
		// before somebody trusts the switch and after the old defect returned its
		// words as a draft without the picture.
		{"I pressed esc and went home while my message was waiting, will it still be sent", "screen"},
		{"my waiting message turned into a draft and lost its picture when I switched chats", "screen"},
		// THE SCOPED THINKING CHORD, asked the five ways people meet it: reaching
		// for paste and finding it bound, wanting one task to think harder,
		// wanting the machine's own default moved, wanting one reminder raised
		// off the standing floor, and asking what the word on a card means.
		{"what does ctrl+v do", "keys"},
		{"what does opt+e do", "keys"},
		{"what does alt+e do", "keys"},
		{"is ctrl+v paste", "keys"},
		{"make this one task think harder", "keys"},
		{"change how hard everything on this machine thinks", "keys"},
		{"why does the card say thinking high", "keys"},
		{"how hard does a reminder think", "home"},
		{"make one reminder think harder", "home"},
		{"why did it ask permission before running that", "permissions"},
		{"what does always mean when I press a", "permissions"},
		{"how do I connect my google account", "accounts"},
		{"how do I connect my Slack workspace", "accounts"},
		{"which services can you connect to", "accounts"},
		{"how do I give my agents GitHub tools", "accounts"},
		{"connect github as a connector for agents", "accounts"},
		{"does disconnecting GitHub on the connectors page stop the factory", "accounts"},
		{"can I run this on my dev box over ssh", "running-on-another-machine"},
		{"can I make a hosted conversation think harder", "running-on-another-machine"},
		{"why is the task roster empty over host", "running-on-another-machine"},
		{"can I start a task on the other machine", "running-on-another-machine"},
		{"task says no task door", "running-on-another-machine"},
		{"can I read a task room from another machine", "tasks"},
		{"I clicked a running task over ssh and it said no task rooms", "tasks"},
		// Host parity is asked from the symptom, not from the name of the wire
		// door. Each phrase therefore has to retrieve the page that owns the
		// visible answer.
		{"why is home empty over ssh", "places"},
		{"someone else is typing", "staying-on-that-machine"},
		{"why does codeaf take ten seconds to start", "staying-on-that-machine"},
		{"my conversation says it ends with this terminal", "staying-on-that-machine"},
		{"codeaf home path too long", "staying-on-that-machine"},
		{"state folder is a longer path than a socket may be named in", "staying-on-that-machine"},
		{"how fast is the connection", "screen"},
		// The two live figures on the working block. People ask for them as
		// "upload and download", as "the arrows", and as the question they are
		// really asking — whether anything is happening at all.
		{"what are the two numbers on the right while it is working", "screen"},
		{"upload and download tokens while it works", "screen"},
		{"what do the up and down arrows next to working mean", "screen"},
		{"how many tokens is this turn using right now", "screen"},
		{"do the token arrows show inside a task room", "screen"},
		// the user’s own words for the gap, 2026-09-10: "at some times I don't see
		// infra provider and tok/sec … maybe when I have follow up".
		{"provider missing", "screen"},
		{"tok/s not showing", "screen"},
		{"no rate after a follow-up", "screen"},
		{"sometimes I don't see the infra provider and tok/sec", "screen"},
		{"why is via missing next to the model", "screen"},
		{"no tok/s when I set a reasoning level", "screen"},
		{"it says the engine is an older codeaf so the provider and tok/s are not shown", "screen"},
		// And the questions the 2026-09-10 column answers: ↑ became the size of
		// the request instead of the summed bill, the side that moved lights
		// up, a jump leaves a receipt, and a hosted task's page draws it too.
		{"is it still working or is it stuck", "screen"},
		{"the tokens are not moving", "screen"},
		{"why did the number on the right light up", "screen"},
		{"the token numbers count up every time I open a task, is it still running", "screen"},
		{"switching tabs makes the tokens count up again from zero", "screen"},
		{"what is the +3.4k next to the up arrow", "screen"},
		{"no token count inside a task", "screen"},
		{"is the up arrow what I am billed for", "screen"},
		{"my click does nothing on the server", "opening-files-from-that-machine"},
		{"does export save to my laptop", "commands"},
		{"which machine's settings are these", "commands"},
		{"the far machine says a different version", "running-on-another-machine"},
		{"how do I stop the old engine", "staying-on-that-machine"},
		{"how many tasks can run at once", "tasks"},
		{"how do I stop a running task", "tasks"},
		{"how do I start a task", "tasks"},
		// The stop verb the chat's own model grew (internal/session's
		// tools_tasks.go). Both halves of it are asked: whether saying so works at
		// all, and the shape somebody arrives in when it did not — the model
		// reported a stop, and the work kept going, because before the verb
		// existed all it could do was say "stop" into the task.
		{"can I tell the chat to stop a task", "task-controls"},
		{"I asked it to stop task 2 and it kept going", "task-controls"},
		// The your-call doors, asked the four ways somebody arrives at them: the
		// hand-over that did not take, the model's own account of why, the second
		// press, and a merge round that died with the process it was running in.
		{"I told codeaf to decide and it still says your call", "task-controls"},
		{"the model says the task graph expired", "task-controls"},
		{"I pressed let codeaf decide twice", "task-controls"},
		{"I pressed resolve it and nothing happened", "task-controls"},
		// The navigation wave: opening a task somebody else's conversation is
		// running, what that page can and cannot say, and the two things about the
		// tasks place a person meets before any of it — what the box does, and why
		// the cursor did not stay where they left it.
		{"I cannot click into a running task", "tasks"},
		{"open a task another window is running", "tasks"},
		{"why is that task page read only", "tasks"},
		{"the task page says it cannot ask what the work is doing", "tasks"},
		{"can I read another conversation's task over ssh", "tasks"},
		{"why does the tasks box say type to filter this list", "tasks"},
		{"my cursor jumped to another task while I was reading", "tasks"},
		{"why is the finished piece at the bottom of the family", "tasks"},
		{"can codeaf parallelize my task", "tasks"},
		{"where is the tasks at once setting", "tasks"},
		{"what section is task.parallel under", "tasks"},
		{"how do I open my tasks on a phone", "tasks"},
		{"how do I get back from a task on my phone", "tasks"},
		{"do tasks touch my working copy", "how-tasks-run"},
		// The run's checker is told the work is in its own copy; a person who
		// saw it read their checkout asks in these words.
		{"did the checker read my checkout instead of the task's copy", "how-tasks-run"},
		{"can a task stop a job it started", "how-tasks-run"},
		// C14: repository placement, protected landings and kept dependency
		// inheritance are reachable in the words a person uses after meeting them.
		{"why didn't my task merge", "how-tasks-run"},
		{"codeaf committed to dev", "how-tasks-run"},
		{"my checkout is on main where did the work go", "how-tasks-run"},
		{"I said in place but it made a branch", "how-tasks-run"},
		{"does a task that depends on kept work see it", "how-tasks-run"},
		{"which branches does codeaf refuse to write", "how-tasks-run"},
		// WHAT A WORKER'S BELT DOES NOT CARRY, asked the way people meet it: as a
		// thing they want done from inside a task, and as the sentence a worker
		// says back when it cannot.
		{"can a task change my settings", "how-tasks-run"},
		{"can a task look up an old conversation", "how-tasks-run"},
		{"can a task start a watch", "how-tasks-run"},
		// What a task inherits that git cannot see, asked the four ways people
		// ask it: the file they are worried about, the folder they do not want
		// reinstalled, and the general form of the question.
		{"does my task see my .env", "how-tasks-run"},
		{"does a task get node_modules", "how-tasks-run"},
		{"can a task run my tests without installing dependencies", "how-tasks-run"},
		{"do tasks get the files git ignores", "how-tasks-run"},
		// WHICH PROJECT THE WORK IS ABOUT, asked the four ways people meet it: the
		// plain question, the conversation opened in the wrong place, the wish to
		// send work somewhere else, and the complaint after it went wrong.
		{"which folder does a task work in", "how-tasks-run"},
		{"I opened codeaf in my home folder where will the task work", "how-tasks-run"},
		{"can a task work in a different repo", "how-tasks-run"},
		{"my task worked in the wrong project", "how-tasks-run"},
		// AND THE ONE PLACE THE GROUND STOPS CLIMBING. `git rev-parse` walks up
		// and out of the folder it is handed, so a workspace made inside the
		// machine's temporary directory used to reach whatever repository
		// happened to be above it; it does not any more, and a task there runs
		// in place instead. These are the words of somebody who noticed the
		// missing branch (#578).
		{"my task under /tmp ran in place instead of getting its own branch", "how-tasks-run"},
		// AND WHAT THE CARD CALLS THAT PLACE. The settled card used to label the
		// directory `worktree`; it says `a branch of your repository` or `its own
		// copy of the folder` now, from the rung that made the world (#194), and
		// somebody reading either phrase for the first time asks this.
		{"where does my task work", "how-tasks-run"},
		{"what does its own copy of the folder mean on the task card", "how-tasks-run"},
		// AND WHETHER THE ADDRESSES IN THE BRIEF ARE ITS OWN. The contract a task
		// is handed is written in the worker's own copy (#566), so somebody who
		// watched their own checkout's path go into a brief asks whether that is
		// where it will write — in the words of the path, the brief, or the
		// contract.
		{"the brief names my project path can the task write there", "how-tasks-run"},
		{"does the task follow the paths in its brief", "how-tasks-run"},
		{"my task was given a path in my checkout will it write there", "how-tasks-run"},
		{"the contract names my repo path", "how-tasks-run"},
		// AND WHAT HAPPENS WHEN THE TWO OF YOU WRITE THE SAME FILE. Somebody who
		// edited a note while a folder task was running asks this in the words of
		// the thing they are afraid of, not in the harness's (#258).
		{"the task wrote over my own edit", "how-tasks-run"},
		{"I changed a file while the task was running", "how-tasks-run"},
		// Written from a real run: the forming block's spinner and count-up stood
		// still for the whole shaping call, because nothing had started the frame
		// clock. These are the words somebody watching that types.
		{"the forming line is stuck", "how-tasks-run"},
		{"the task spinner is not moving", "how-tasks-run"},
		// Written from a real run: a task proposed in a conversation opened with
		// no project died in no time at all with "could not prepare a working
		// copy: this task needs a project". It does not any more, and these are
		// the words somebody who saw that sentence types.
		{"task failed saying it needs a project", "how-tasks-run"},
		{"task in a conversation with no folder", "how-tasks-run"},
		{"do tasks work when there is no repository", "how-tasks-run"},
		{"where does a task run if I did not open a project", "how-tasks-run"},
		// Written from a real run: a task that generated two images was landed
		// as "6 steps without progress" and the person had to go and find the
		// files themselves. Both halves are questions they then ask.
		{"why did my task stop for no progress", "how-tasks-run"},
		{"does generating an image count as progress", "how-tasks-run"},
		{"where did the files go when my task was stopped", "how-tasks-run"},
		// A headless worker that repeatedly reaches one command's timeout names
		// its own ending now, and these are the words of somebody watching it.
		{"my command keeps timing out and it just runs it again", "adaptive-runs"},
		{"why did the worker stop after the same command timed out", "adaptive-runs"},
		// Written from #568: a task ran an eight-minute test suite, could not
		// wait on it, polled it with sleep and tail, was read as repeating
		// itself and killed a run that was passing. Both halves are what the
		// person then asks — is my task stuck, and does the wait cost it.
		{"is my task stuck while it waits for its test suite", "how-tasks-run"},
		{"does waiting for a long command use up my task's hour", "how-tasks-run"},
		// The words under a stopped row, asked the way the rail spells them and
		// the way a person who has not read it asks.
		{"my task says lost the connection what does that mean", "how-tasks-run"},
		{"task went in circles", "how-tasks-run"},
		// Written from a real run: a worker whose last six calls were distinct,
		// successful git commands was cut off and its row said it had gone in
		// circles. Both halves of the correction have to be findable — the word
		// under the row, and the note the worker was actually being handed.
		{"it said going in circles but it was working", "how-tasks-run"},
		{"what does the silent note mean", "keys"},
		{"what does the exclamation mark next to a task mean", "how-tasks-run"},
		{"task blocked by another task", "how-tasks-run"},
		{"did my task see all of the earlier tasks' work", "how-tasks-run"},
		{"why did my task only see part of the earlier task's report", "how-tasks-run"},
		{"does the task get everything the previous task found", "how-tasks-run"},
		{"why does it say not accepted under my task", "how-tasks-run"},
		// Written from a real run too: a task that split its work sat waiting for
		// its parts and was killed as stuck, and a sibling fast-forwarded its own
		// copy onto main and reported somebody else's fixes as its own.
		{"why is my task waiting on its parts", "how-tasks-run"},
		{"can a task run git pull", "how-tasks-run"},
		// The two stages a person waits through with the work not obviously
		// moving. They are asked in front of a card that has only just appeared
		// and a status line nobody has read before, so they are asked in the
		// words on the screen and in the words of somebody who thinks it hung.
		{"my task says sizing the work", "how-tasks-run"},
		{"task appeared and then nothing happened", "how-tasks-run"},
		{"how long does sizing the work take", "how-tasks-run"},
		{"what does briefing a worker mean", "how-tasks-run"},
		{"it said briefing a worker and nothing appeared", "how-tasks-run"},
		// And the request the reading is waiting on, now that it is drawn: asked
		// by somebody looking at a figure beside the sizing word.
		{"sizing the work says thinking and a down arrow number", "how-tasks-run"},
		// The failure that happens BEFORE any of that: the folder itself would
		// not freeze. It is asked with the sentence on screen, and the sentence
		// belongs to the failure table rather than to the brief that did not
		// match its world, which is the other landing with "world" in it.
		{"my task's world could not be sealed", "how-tasks-run"},
		// WHERE a task may write, which is a different question from WHOSE work
		// it may take — and the one a person asks after reading a refusal that
		// named a directory they recognise.
		{"can a task edit files in another repo", "how-tasks-run"},
		{"why did the task say outside your copy", "how-tasks-run"},
		{"my task wrote in the wrong repository", "how-tasks-run"},
		{"can a task push or open a PR", "how-tasks-run"},
		{"why can a task not push", "how-tasks-run"},
		{"is a task allowed to use gh api", "how-tasks-run"},
		{"why was my task not allowed to merge main", "how-tasks-run"},
		{"my task says git merge is not yours to run", "how-tasks-run"},
		// #85 flagged the token on a task's belt as an open hole; the read is
		// refused inside a task now, and these are the words somebody meets it in.
		{"can a task read my github token", "how-tasks-run"},
		{"my task said gh auth token is not yours to run", "how-tasks-run"},
		{"does a task have my credentials", "how-tasks-run"},
		// Written from a real run: a task made a symlink so a scorer would find
		// its fixtures, measured against the symlink, and reported the work done.
		// The check now runs somewhere the symlink is not, and these are the
		// questions somebody asks when a task comes back incomplete over it.
		{"where does the check run", "how-tasks-run"},
		{"why did my task fail on a file it says it created", "how-tasks-run"},
		{"does the checker see the files my task installed", "how-tasks-run"},
		{"the check said my tests fail but they were already failing before the task", "how-tasks-run"},
		// Written from a real run: the worker's last line scrolled past and then
		// the card said nothing for minutes while a check and a round ran, and
		// the person watching concluded the work had hung.
		{"task says checking what it left", "how-tasks-run"},
		{"closing gaps what does that mean", "how-tasks-run"},
		{"the task finished but the card is still busy", "how-tasks-run"},
		{"my task went quiet after the last line", "how-tasks-run"},
		{"what does round 1 of 1 mean under my task", "how-tasks-run"},
		{"why does my task say not done under it", "how-tasks-run"},
		// Written from a real run: a task was landed, lost bash, read and grep to
		// the landing turn, was answered "Unknown tool" eight times, was nudged
		// three times for the retries that answer invited, and then saved two
		// source files it had no way left to build.
		{"why does my task say a tool was withdrawn", "how-tasks-run"},
		{"my task says unknown tool bash", "how-tasks-run"},
		{"why were the files my task saved called unverified", "how-tasks-run"},
		{"what does this conversation cost", "models-and-cost"},
		// The same question in the two plainest ways somebody types it, which
		// are both about the money and neither of which uses the word cost as a
		// verb the way the line above does.
		{"how much has this conversation cost", "models-and-cost"},
		{"what has this chat cost me", "models-and-cost"},
		// And the money read off the row rather than out of /cost: the figure
		// that used to arrive from the conversation somebody had just left.
		{"the money jumped when I switched chats", "models-and-cost"},
		{"how do I switch model", "models-and-cost"},
		{"what happens when the conversation gets too long", "models-and-cost"},
		// Written from a live task that compacted fifteen times in six minutes.
		{"why does it keep compacting", "compacting-over-and-over"},
		{"it compacts after every step", "compacting-over-and-over"},
		{"compacting over and over", "compacting-over-and-over"},
		// And the knob for it, asked the four ways somebody reaches for it: the
		// flag, the settings row's own words, and the two things they want it to
		// do.
		{"what does --context-fill do", "compacting-over-and-over"},
		{"context fill setting", "compacting-over-and-over"},
		{"make it compact sooner", "compacting-over-and-over"},
		{"stop it compacting so early", "compacting-over-and-over"},
		// The fold marker now names the journal path, asked the ways somebody
		// meets a conversation that just got shorter: where the work went, and
		// how to read it back.
		{"where did the folded messages go", "compacting-over-and-over"},
		{"how do I get the compacted text back", "compacting-over-and-over"},
		{"what happened to the earlier messages", "compacting-over-and-over"},
		// Summaries came back as compaction's last rung on 2026-09-28.
		{"does codeaf summarize my conversation", "compacting-over-and-over"},
		{"when does compaction write a summary", "compacting-over-and-over"},
		// A tool-less model is told once rather than retried every turn (2026-09-28).
		{"why does it say the model can't use tools", "models-and-cost"},
		{"what does retry removed tools mean", "models-and-cost"},
		{"what does the summary keep", "compacting-over-and-over"},
		{"does it work on a narrow phone width terminal", "screen"},
		{"why is my table cut off", "screen"},
		{"why does the receipt say the compiler supplied no reading", "adaptive-runs"},
		{"the run said empty goal and did nothing", "adaptive-runs"},
		// A file the review called a change even though the run only read it,
		// asked in the three ways the person meets the false account.
		{"it said I only changed one file and I changed none", "adaptive-runs"},
		{"why did it name a file I only told it to read", "adaptive-runs"},
		{"the review complained about a file I never wrote", "adaptive-runs"},
		// A rule the person stated about what the run may DO, asked the four ways
		// somebody meets it: before they run, and after the run broke it.
		{"I said change no files and it changed files", "adaptive-runs"},
		{"can I tell it not to touch anything", "adaptive-runs"},
		{"how do I stop a run writing outside one folder", "adaptive-runs"},
		{"it broke a rule I set", "adaptive-runs"},
		{"what is a harness", "saved-shapes-of-work"},
		{"what is a delegate", "delegates"},
		{"can you hand this whole task to another coding agent", "delegates"},
		{"what does the command for a delegate do", "delegates"},
		{"delegate this to another coding agent", "delegates"},
		{"why can't the delegate ask me anything", "delegates"},
		{"why is there no command for my delegate", "delegates"},
		{"where does a delegate's work go, does it squash the commits", "delegates"},
		// sec, the auditing program codeaf carries, asked the way
		// somebody wants a security review: by its job, not its name.
		{"how do I run a security review of my repo", "sec"},
		{"can codeaf scan my code for vulnerabilities", "sec"},
		{"audit only my changes for security problems", "sec"},
		{"where is the security audit report and the sarif file", "sec"},
		{"will the security audit change or commit my files", "sec"},
		{"how much does a security audit cost", "sec"},
		{"fix the vulnerabilities the security audit found", "sec"},
		{"why does the sec task page show the same hunter lines over and over", "sec"},
		{"do I need to clear out the old security audit before running it again", "sec"},
		{"how many turns does each security audit agent get", "sec"},
		{"find the last security audit's report from another conversation", "sec"},
		{"the program finished but the chat said nothing, no summary", "delegates"},
		// review, the reviewing program codeaf carries, asked the way somebody
		// wants a pull request reviewed: by its job, not its name.
		{"review my pull request", "review"},
		{"can codeaf do a code review of a github PR", "review"},
		{"review the pull request for the branch I am on", "review"},
		{"review a PR in a private repository, repository not found", "review"},
		{"post the code review as comments on the pull request", "review"},
		{"where is the full code review report", "review"},
		{"how much does a pull request review cost and how long does it take", "review"},
		{"fix the blocking findings from the code review", "review"},
		{"can the review program look at my uncommitted changes or a gitlab merge request", "review"},
		// senior-dev, the program codeaf carries, asked the ways somebody meets
		// it: what the command does, whether it will stop to ask, where its
		// commits went, what it cost, its flags, and why a Windows build has none.
		{"what does /senior-dev do", "senior-dev"},
		{"will senior-dev stop and ask me questions while it works", "senior-dev"},
		{"where did senior-dev's commits go", "senior-dev"},
		{"why does senior-dev make wip(edit) commits in my pull request", "senior-dev"},
		{"who writes the commit message for senior-dev's work", "senior-dev"},
		{"how much does a senior-dev run cost", "senior-dev"},
		{"which model is my senior-dev run using", "senior-dev"},
		{"why does senior-dev keep compacting every few steps", "senior-dev"},
		{"senior-dev refused my model as too small", "senior-dev"},
		{"senior-dev says it could not learn how much its model holds", "senior-dev"},
		{"how do I read the whole brief senior-dev was given", "senior-dev"},
		{"scroll senior-dev's brief", "senior-dev"},
		{"senior-dev finished my new file but it is not on the branch", "senior-dev"},
		{"will senior-dev commit my credentials.json", "senior-dev"},
		{"what models was senior-dev launched with", "senior-dev"},
		{"does a senior-dev run have its own dollar limit", "senior-dev"},
		{"what flags does codeaf senior-dev take", "senior-dev"},
		{"why is there no /senior-dev on windows", "senior-dev"},
		{"run senior-dev on a benchmark task from a repository I have not cloned", "senior-dev"},
		{"can senior-dev work in a folder that is not a git repository", "senior-dev"},
		{"senior-dev says workspace is not a git repository", "senior-dev"},
		{"senior-dev finished but its work is not in my folder", "senior-dev"},
		{"how do I merge senior-dev's branch", "senior-dev"},
		{"which models does senior-dev use", "senior-dev"},
		{"can I tell senior-dev something while it works", "senior-dev"},
		{"senior-dev is going the wrong way, how do I redirect it", "senior-dev"},
		{"send senior-dev a message to stop chasing the flaky test", "senior-dev"},
		{"make senior-dev use my crew models", "senior-dev"},
		{"how long did the senior-dev run take", "senior-dev"},
		{"can a senior-dev task wait for another task to finish first", "senior-dev"},
		{"retry a senior-dev task that failed", "senior-dev"},
		{"senior-dev's page still says running after codeaf crashed", "senior-dev"},
		{"codeaf closed while senior-dev was running where is its work", "senior-dev"},
		{"my ssh connection dropped during codeaf senior-dev", "senior-dev"},
		{"can my other window see the senior-dev run", "senior-dev"},
		{"watch a senior-dev run from another window", "senior-dev"},
		// Its page is the actions it took, each under the step of its process,
		// asked the ways somebody watching it would ask.
		{"what is senior-dev doing", "senior-dev"},
		{"what do the steps on senior-dev's page mean", "senior-dev"},
		{"how do I see senior-dev's raw calls to its model", "senior-dev"},
		// And its badge, asked by somebody who has just seen a bracketed word on a
		// task and does not know what it is, and by somebody looking for one.
		{"how do I tell a senior-dev task from a normal task", "senior-dev"},
		{"what does [senior-dev] mean on a task", "senior-dev"},
		{"what is the [sd] next to a task on the side list", "senior-dev"},
		{"which of my tasks are senior-dev's", "senior-dev"},
		{"does every delegate get its own badge", "delegates"},
		// And whether codeaf reaches for it on its own, asked the ways somebody
		// who has just watched it do the work itself, or wants it to, puts it.
		{"will codeaf use senior-dev by itself", "senior-dev"},
		{"when does codeaf hand work to senior-dev", "senior-dev"},
		{"how do I make codeaf use senior-dev", "senior-dev"},
		{"I asked for senior-dev and it did the work itself", "senior-dev"},
		{"how do I stop it using senior-dev for this", "senior-dev"},
		{"will codeaf hand work to a program without being asked", "delegates"},
		{"is naming a delegate enough to make codeaf use it", "delegates"},
		{"I typed a correction and it forgot I named the delegate", "delegates"},
		{"does a correction undo naming a program", "delegates"},
		{"why did it revert the delegate's commit itself instead of using the delegate", "delegates"},
		{"which folder does a delegate work in", "delegates"},
		// A program works in the folder itself, on a branch of its own in a
		// repository (internal/session's programfolder.go), asked the ways
		// somebody meets it: where the work went, whether their branch moved,
		// how to get back, and the refusals that stop a run before it starts.
		{"where does senior-dev put its work", "senior-dev"},
		{"does senior-dev change my branch", "senior-dev"},
		{"how do I go back to my own branch after senior-dev", "senior-dev"},
		{"senior-dev says my branch moved during the run", "senior-dev"},
		{"senior-dev refused: changes that are not committed", "senior-dev"},
		{"senior-dev says my folder is busy", "senior-dev"},
		{"why can't I run senior-dev in a folder inside the one another run is working in", "senior-dev"},
		{"can I run senior-dev in a folder that is not a git repo", "senior-dev"},
		{"where do senior-dev's notes go", "senior-dev"},
		{"senior-dev crashed with projection.lock no such file or directory", "senior-dev"},
		{"keep senior-dev's session database outside the folder", "senior-dev"},
		{"why can't codeaf edit files while senior-dev is working", "senior-dev"},
		{"my task was refused because senior-dev is working in the folder", "senior-dev"},
		{"the delegate was refused because of uncommitted changes", "delegates"},
		{"I pressed stop while the chat was answering a program that ended", "delegates"},
		{"the harness I just had built is not in /subharness", "subharnesses"},
		{"how do I run a harness I had designed", "subharnesses"},
		// The card codeaf raises by itself, asked the three ways somebody meets
		// it: a card they did not open, the answer they want to give it, and
		// the one that arrived while they were away from the keyboard.
		{"a card popped up offering to run a program", "subharnesses"},
		{"how do I say no to the offer to run something", "subharnesses"},
		{"what happens if I ignore the card it raised", "subharnesses"},
		// The harness lane's two questions after they moved onto the block, asked
		// in the words of somebody who learned the keys that are gone: enter no
		// longer runs an offer, e no longer asks for a change, and the two chords
		// pinned in a design's room do not exist.
		{"how do I keep the harness design it just wrote", "saved-shapes-of-work"},
		{"how do I ask for a design to be different", "saved-shapes-of-work"},
		{"what key runs the harness it offered", "saved-shapes-of-work"},
		{"how do I approve a design without leaving its room", "saved-shapes-of-work"},
		{"what happened to ctrl+k and ctrl+x on a design", "saved-shapes-of-work"},
		// The connect offer after it moved onto the block, asked by somebody who
		// learned the keys that are gone and by somebody meeting the key box for
		// the first time.
		{"what key connects the account it is asking about", "accounts"},
		{"enter does not connect the account any more", "accounts"},
		{"where do I paste the key it is asking for", "accounts"},
		{"how do I say not now to a key it wants", "accounts"},
		{"how do I start codeaf", "starting-codeaf"},
		{"why did it refuse to run git stash", "starting-codeaf"},
		{"it would not stash my changes on an unattended run", "starting-codeaf"},
		{"what git will it not run when left on its own", "starting-codeaf"},
		// The unattended run that would not finish, asked the four ways somebody
		// meets it: the line it stopped on, the loop they watched, the note at
		// the cap, and the check it kept failing over a file they never wrote a
		// check for (#468).
		{"it stopped and said the same thing was still left", "starting-codeaf"},
		{"it kept repeating the same thing", "starting-codeaf"},
		{"why does it say carry on", "tasks"},
		// AND THE SAME LOOP OVER WORK OF ITS OWN: one of two quick tasks landed,
		// the reply that answered the landing was pushed on three times over the
		// other, and the person met it as a reply that would not leave a running
		// task alone.
		{"it keeps asking about a task that is still running", "tasks"},
		{"it said a file does not pass", "starting-codeaf"},
		{"a task waiting on one that did not finish", "starting-codeaf"},
		// AND THE THREE ENDINGS OF THE SAME RUN (#513), asked the ways somebody
		// meets them: the turn that ended instead of starting more work, the
		// landing nobody could check under the posture that decided it, and the
		// work that never came home.
		{"why did it stop at a task that was finished", "starting-codeaf"},
		{"it ended without starting more work", "starting-codeaf"},
		{"it said nothing was left but the work was not finished", "starting-codeaf"},
		{"it kept working after everything was finished", "starting-codeaf"},
		{"a task died on the wire and the run would not stop", "starting-codeaf"},
		{"it keeps saying the tests fail but they were already failing", "starting-codeaf"},
		{"why did it run the tests again at the end", "starting-codeaf"},
		{"it said unchecked when it finished", "starting-codeaf"},
		{"it ran out of time running the test suite", "starting-codeaf"},
		{"why did it move my work to a task after five minutes", "starting-codeaf"},
		{"it kept running tests for ten minutes and then handed the work over", "starting-codeaf"},
		{"it says nothing has been finished yet but it did the work itself", "starting-codeaf"},
		{"the reader timed out and then it did the whole fix twice", "starting-codeaf"},
		// The headless door of the same unattended posture (#535), asked as the
		// budget, the missing start and the screenless carry-on somebody meets.
		{"can I leave a headless run going with a budget", "starting-codeaf"},
		{"my --once yolo run never started a task", "starting-codeaf"},
		{"does a run with no screen carry its own work on", "starting-codeaf"},
		{"does a time limit stop a running task", "starting-codeaf"},
		{"it says needs your look but I ran it with yolo", "tasks"},
		{"what does taken as it stands mean", "tasks"},
		{"it says it could not be brought home", "tasks"},
		{"why am I asked twice about a task that could not be brought home", "tasks"},
		{"checked on the second try", "how-tasks-run"},
		{"one call ran without answering and was abandoned", "how-tasks-run"},
		{"the window closed before a second", "how-tasks-run"},
		// A check the clock cut (#941), asked as the row a person meets and as
		// the question under it: was the work wrong, or did the checker run out.
		{"my task says the check ran out of time", "how-tasks-run"},
		{"does the check running out of time mean my work is wrong", "how-tasks-run"},
		{"the checker was cut off while it was thinking", "how-tasks-run"},
		// The isolation people meet as a bug: the task read the committed file
		// and they are looking at an edited one.
		{"the task did not see my unsaved changes", "how-tasks-run"},
		{"my task worked on an old version of the file", "how-tasks-run"},
		// A task that split itself while holding unfinished work: its parts start
		// from that world, frozen once at the split. Asked the three ways a
		// person meets it — the artefacts, the freeze, and the commit they find
		// in the history.
		// A reply moved to a task while pieces the conversation handed out are
		// still running: the coordinating half stays here (#567). Asked the three
		// ways somebody meets it — the line they read, the block left in the
		// transcript, and the worker that could not see what it was told to wait
		// for.
		{"it said the rest stays here for when the pieces already out land", "tasks"},
		{"what does what stays here for when the pieces already out land mean", "tasks"},
		{"my task was told to wait for my other tasks and could not see them", "tasks"},
		{"it said this is all about the pieces already out", "tasks"},
		{"do the parts see the parent's unfinished work", "tasks"},
		{"when is the parent's work frozen for its parts", "tasks"},
		{"what is the wip commit before a split", "tasks"},
		// The owned workspace, asked the two ways it actually gets discovered:
		// before, wondering where the work will land, and after, when the folder
		// went and took the work with it.
		{"where do task files go when I did not open a project", "starting-codeaf"},
		{"deleted my chat and lost the files the task made", "starting-codeaf"},
		// The first-run setup, asked the four ways somebody meets it: arriving,
		// wanting the key in, seeing the screen, and wanting to undo an answer.
		{"first time setup", "getting-started"},
		{"set up my api key", "getting-started"},
		{"openrouter key", "getting-started"},
		{"change what I picked during setup", "getting-started"},
		{"first prompt hung", "getting-started"},
		{"/model switches", "getting-started"},

		// The empty screen, asked the ways somebody meets it: an opening frame
		// with nothing on it, a column they expected and cannot see, a box that
		// is not where boxes usually are, and a status row with no numbers.
		{"why is the screen empty when I open codeaf", "empty-screen"},
		{"where is the task column on a new conversation", "empty-screen"},
		{"what happened to the sidebar", "empty-screen"},
		{"why is the message box in the middle of the screen", "empty-screen"},
		{"why does the status line not show the cost before I type", "empty-screen"},
		{"what does try what is in this folder mean", "empty-screen"},
		{"where did the recent sessions list go", "empty-screen"},
		{"why does home show a session id for an untitled chat", "home"},
		{"the hint line stayed after I resized", "places"},

		// A task's page with heavy tool use, asked the ways the screenshot
		// provoked: the wheel doing nothing, the calls that are not there, and
		// a frame that is mostly blank.
		{"can't scroll in a task", "reading-a-task-page"},
		{"how do I see earlier tool calls in a task", "reading-a-task-page"},
		{"task page is empty", "reading-a-task-page"},
		{"the task page is stuck at the top", "reading-a-task-page"},
		{"what does scroll up or ctrl+o mean", "reading-a-task-page"},
		// A ROOM THAT WAS DEAD WHILE THE WORK WAS ALIVE. The first is the exact
		// sentence the screenshot provoked — a running job's page drawing the
		// landed foot — and the second is what the person wanted the page to be
		// doing instead. The third is how somebody says it before they have
		// noticed which of the two is wrong.
		{"the task page says finished but it is still running", "reading-a-task-page"},
		{"can I watch a background job's log", "reading-a-task-page"},
		{"the task page looks stuck", "reading-a-task-page"},
		// And the word at the top of that page, asked by somebody reading one
		// they have never seen before. The header has a stage the page did not
		// list until the sizing reading was drawn on it.
		{"the task page header says sizing the work", "reading-a-task-page"},
		{"my new task page shows asking a model thinking with a star", "reading-a-task-page"},
		// WHAT A TASK'S PAGE SAYS ABOUT ITS OWN WORK, now that it says it: the
		// figure at the end of a call's row, the line a cut attempt leaves
		// behind, and the one dim line on the page that names a gate nobody
		// pressed a key for. All three were facts the conversation had and a
		// task's page did not (#252).
		{"how long did that call take in the task", "reading-a-task-page"},
		{"why does the task page say the model went quiet mid-reply", "reading-a-task-page"},
		{"guardian allowed on my task page", "reading-a-task-page"},
		// This pair separates one task's own clock from the machine-wide tasks
		// place row whose age a person is reading.
		{"when did this task start", "reading-a-task-page"},
		{"an old task says now", "tasks"},
		// THE CLAUSE ON A CORRECTION, asked by somebody who has just watched it
		// appear and fade (#252). They are not looking for "steering" — the word
		// on their screen is `delivered`, and it is beside words they typed
		// themselves, so that is what they type.
		{"what does delivered mean after the message I typed into a task", "reading-a-task-page"},
		{"I steered a task that was waiting on its pieces, what is the line after my words", "tasks"},
		// AND THE SAME PAGE ONCE IT FOLDS ITS SETTLED WORK (#252, ruling 1). The
		// chips are new furniture on a page people already knew, so they are asked
		// the three ways somebody meets one: not knowing what the mark is, not
		// knowing what the key beside it does, and — the way it is actually
		// reported — not seeing the calls at all and assuming they are gone.
		{"what are the little chips on the task page", "reading-a-task-page"},
		{"what does ctrl+e do on a task page", "reading-a-task-page"},
		{"why can I not see the tool calls the task made", "reading-a-task-page"},
		{"my task page is hiding most of the work", "reading-a-task-page"},
		{"what is that line over the tool calls", "reading-a-task-page"},
		{"why did the work collapse into captions", "reading-a-task-page"},
		{"how do I see what a caption did", "reading-a-task-page"},
		// And the landing word that stopped being the engine's: a person reading
		// `in your own folder` off a settled card has to be able to ask what it
		// means in exactly those words.
		{"the card says in your own folder, what does that mean", "tasks"},

		// The second wave, added after probing the corpus the way it is
		// actually queried. Each of these reached the wrong page until the
		// asker's own words were written into a heading, which is the fix this
		// test is meant to provoke.
		// The working discipline the chat itself is taught, asked the two ways
		// people meet it: wanting to know how codeaf will go about the job, and
		// asking why it went looking before it started building.
		{"how do you decide how to go about a piece of work", "what-i-can-do"},
		{"why did you search for something that already exists before building it", "what-i-can-do"},
		{"can you delete files", "what-i-can-do"},
		{"do write edit and ls use the far disk over --host", "what-i-can-do"},
		{"can you run tests for me", "what-i-can-do"},
		{"can you start a dev server", "what-i-can-do"},
		{"how do I see what a background job printed", "what-i-can-do"},
		// The jobs-on-the-column wave. A person watching an empty right-hand
		// column while a long command ran asks about the COLUMN, not about the
		// jobs tool, so these have to land on the page that owns the column.
		{"why is nothing showing on the right while a command is running", "tasks"},
		{"does a background job show up on the task column", "tasks"},
		{"the job is drawing over my chat", "tasks"},
		{"stray lines painted over the conversation", "tasks"},
		{"what is the row for my dev server on the right", "tasks"},
		{"can I stop a background job from the sidebar", "tasks"},
		// The jobs-own-section wave: a job is a third section, named, paged, and
		// stoppable from that page. These have to land on the page that owns the
		// column, in the words somebody actually types.
		{"how do I stop a background job", "tasks"},
		{"kill a server I started", "tasks"},
		{"what is running in the background", "tasks"},
		{"the jobs list on the right", "tasks"},
		{"why is my job called that", "tasks"},
		{"where is a job's log path", "tasks"},
		{"stop a job from its page", "tasks"},
		{"do you ask before running rm", "permissions"},
		{"can the agent run rm -rf / or delete my home folder with no Approve button", "permissions"},
		{"why did it say denied by the person when I did not deny", "permissions"},
		{"does git status need approval", "permissions"},
		{"what is yolo mode", "permissions"},
		{"does --yolo show on the status line", "screen"},
		{"turn on yolo mode without restarting", "permissions"},
		{"run without asking for this conversation", "permissions"},
		{"what does alt+y do", "keys"},
		{"what is the approvals chip above the message box", "keys"},
		{"is there a command to change the approval posture", "commands"},
		{"how do I make it stop asking every time", "permissions"},
		{"what model is it using right now", "models-and-cost"},
		{"how do I give it a longer context", "models-and-cost"},
		{"how do I make it think harder", "models-and-cost"},
		// And the reading of the crew that is not the profile's: a run under
		// `--one-model` names the flag on the status line and is owed no crew
		// receipt, because the flag is what seats every call (#444).
		{"why does the status line say one model", "models-and-cost"},
		{"why is it slow over ssh", "running-on-another-machine"},
		// A thought that has gone quiet, asked the way somebody asks it: the
		// patience is measured against how the model usually thinks, so
		// the question has to reach the lanes page rather than the model one.
		{"how does codeaf choose its patience for a model that is thinking?", "lanes"},
		// The echo and the push, in the words somebody actually types when they
		// notice either one.
		{"why is my message dimmer than usual over --host", "running-on-another-machine"},
		{"my message disappeared after I sent it over ssh", "running-on-another-machine"},
		{"does my message show up straight away over --host", "running-on-another-machine"},
		{"why did the status line stop moving when the connection dropped", "running-on-another-machine"},
		{"does it support markdown tables", "screen"},
		// From the screenshot that provoked the right column's rebuild: the
		// figures at a tool row's right end were cut down to `0…`, and "what
		// does that mean" is the first thing anyone asks about them.
		{"what does the time on the right of a tool call mean", "screen"},
		// And from the screenshot that provoked the one-row clamp: a long bash
		// command spilling over the frame, asked in the four vocabularies people
		// actually reach for — wrapping, spilling, taking too many lines, and
		// wanting the whole command back.
		{"why does a long bash command wrap onto several lines", "screen"},
		{"a tool call is running off the edge of the screen", "screen"},
		{"one tool call is taking up four rows", "screen"},
		{"how do I see the whole command of a tool call", "screen"},
		{"why is the colour from go test output missing", "screen"},
		// The action marks in the compact working block, asked in the words
		// somebody actually reaches for. Nobody knows the word "family" or
		// "category" for this — they say "icon", "symbol", "little mark", or
		// they describe the character they are looking at.
		{"what are the little icons next to the steps while it works", "screen"},
		{"what does the symbol in front of a step mean", "screen"},
		{"what is the pencil next to the progress line", "screen"},
		{"do I need a nerd font for the icons", "screen"},
		{"can the icon beside a step be wrong", "screen"},
		{"how do I copy text out", "keys"},
		// The pointer gestures themselves: the one everybody already owns, and
		// the complaint they arrive with when the sweep took more than they
		// meant it to.
		{"select a word with the mouse", "keys"},
		{"why did copying take the whole line instead of the words I dragged over", "keys"},
		// Selection and undo in the message box use familiar editing words.
		{"how do I select text in the message box", "keys"},
		{"I cannot highlight text in the input bar", "keys"},
		{"can I drag to select what I typed in the input box", "keys"},
		{"undo what I typed", "keys"},
		{"ctrl+z", "keys"},
		{"how do I redo in the message box", "keys"},
		{"why does ctrl+shift+z just undo again", "keys"},
		{"does ctrl+z suspend codeaf", "keys"},
		{"I deleted too much with ctrl+u can I get it back", "keys"},
		{"select all the text in the box", "keys"},
		{"can I turn off the mouse", "keys"},
		{"can you look at a screenshot I paste", "keys"},
		{"do I see my own screenshot in the conversation", "keys"},
		// The wave that made a dropped file attach: the words people use for it
		// are "drag", "drop" and the token they then find in their own sentence.
		{"can I drag and drop an image into the message box", "keys"},
		{"what does image #1 in my message mean", "keys"},
		{"why did the path I pasted turn into a token", "keys"},
		{"where do I change settings", "commands"},
		{"what is codeaf", "starting-codeaf"},
		{"what happened to aforge", "starting-codeaf"},                // legacy-name
		{"is this the same thing as aforge", "starting-codeaf"},       // legacy-name
		{"is this the CodeAF from the benchmarks", "starting-codeaf"}, // legacy-name
		{"why is the folder called .codeaf now", "starting-codeaf"},
		{"can you access my email", "accounts"},

		// The eighth wave: the chat knowing about the person's OTHER terminals.
		// Both of these were asked of a build where the answer was "no", and
		// both are asked again the moment it becomes yes — a person with three
		// windows open on one repository wants to know whether the one in front
		// of them is working from a picture of the world that includes the
		// others.
		{"do you know what my other windows are doing", "tasks"},
		{"will you notice work from another terminal", "tasks"},
		{"what else is running on this project right now", "tasks"},
		{"what tasks are running outside this chat", "tasks"},
		{"what is running in my other projects", "tasks"},

		// The ninth wave: one terminal, several conversations. The first two are
		// asked by somebody who read the old refusal and wants to know whether
		// it still stands; the rest are the four things a person does with the
		// feature the moment they find it.
		// Home's box answers a slash the way a chat's does, and the question is
		// asked in all the words people reach for: the command by name, the verb,
		// and the worry that it will be sent as a message instead.
		{"can I type /settings on home", "home"},
		{"can I run a slash command from the home screen", "home"},
		{"what will a slash command do on the home screen before I press enter", "home"},
		{"does /compact open a conversation when I type it on home", "home"},
		{"attach a file before starting a conversation", "home"},
		{"how do I pick which folder my next conversation opens in", "home"},
		{"typing /model on home starts a conversation instead of running it", "home"},
		{"open another project from home", "home"},
		{"enter does nothing on home", "home"},
		{"why does it say elsewhere", "home"},
		{"can I work on two repos in one terminal", "home"},
		{"can I work on two projects at once", "home"},
		{"how do I switch back to the last conversation", "keys"},
		{"how do I switch to my other chat", "home"},
		{"is my other conversation still running", "home"},
		{"does my draft move when I switch", "home"},
		// HOW MANY CAN BE OPEN AT ONCE, asked by somebody who remembers being
		// refused at eight, by somebody who has never heard of the cap, and by
		// somebody who watched a quiet one get let go of. Doors still never
		// refuse another; past twelve a quiet conversation left alone may be
		// let go of, and the page that answers is the one that says both.
		{"how many conversations can I have open at once", "home"},
		{"is there a limit on how many chats I can open", "home"},
		{"why can I not open another conversation", "home"},
		{"too many conversations open", "home"},
		{"does codeaf close old chats", "home"},
		{"what does quiet a while mean", "home"},
		{"what does let go mean on a conversation", "home"},
		// WHAT A ROW SAYS WHEN ITS CONVERSATION IS ABOUT SOMEWHERE ELSE, and the
		// search that finds it. The first is somebody reading a word off their
		// own screen; the rest are somebody looking for a conversation they know
		// the subject of and not the folder it was held in.
		{"what does also about mean on home", "home"},
		{"why does a row say also about", "home"},
		{"find the conversation about a folder", "home"},
		{"search home by folder name", "home"},
		// The onboarding wave: home is always reachable, and an empty home is a
		// designed screen. Each of these is asked on a fresh machine, by
		// somebody who tried the gesture on day one.
		{"space space does nothing", "home"},
		{"home is empty", "home"},
		{"how do I get back to home with one chat", "home"},
		{"why is home empty", "home"},
		{"can I open home with only one conversation", "home"},
		// The gesture widened: two spaces answer from every place, not only
		// from a conversation, and these are asked from where a person is
		// standing when they want out of it.
		{"how do I get back to the home screen from the tasks page", "home"},
		{"double space does not go home from the memory page", "home"},
		{"does closing one conversation quit codeaf", "commands"},
		{"the app crashed in the middle of a reply, does it carry on?", "running-from-the-terminal"},
		{"how do I close just this chat", "commands"},
		{"will ctrl+c kill my other project's tasks", "keys"},
		{"does my approval question expire while I am in another chat", "permissions"},

		// The fourth wave, and it is the one this build most needs to answer
		// out of a page rather than out of the model's imagination: codeaf
		// carrying something from one conversation into the next. Every one of
		// these is a question somebody asks the first time they notice it
		// happening, and the honest answers — what is kept, who decides, and how
		// to empty it — are all on one page.
		{"how do I see what you remember about me", "what-i-remember"},
		{"how do I make you forget something", "what-i-remember"},
		{"can you remember my preferences for next time", "what-i-remember"},
		{"what happened to my memory.md file", "what-i-remember"},
		{"how do I turn memory off", "what-i-remember"},
		{"it said memory is off but I never turned it off", "what-i-remember"},
		{"why does it say could not open graph.db", "what-i-remember"},
		{"codeaf printed out of memory 14 on startup", "what-i-remember"},
		// The upgraded-store failure a person saw on the terminal: the exact
		// sentence has to reach the page that tells them the file is fine and
		// what to restart.
		{"it said no such column: owner when codeaf opened", "what-i-remember"},
		{"memory is off for this session: initialize memories schema: no such column: owner", "what-i-remember"},
		{"where is my memory file kept on disk", "what-i-remember"},
		{"can I copy my memories to another machine", "what-i-remember"},
		{"how do I see what codeaf remembers", "what-i-remember"},
		{"how do I edit a memory", "what-i-remember"},
		{"how do I undo forgetting one", "what-i-remember"},
		{"where did a memory come from", "what-i-remember"},
		// SCREEN 1f's own verb, asked the three ways somebody meets it: from the
		// foot they are reading, from the key they just pressed, and from what
		// they wanted to do with the line in front of them.
		{"ask me about it", "what-i-remember"},
		{"what does enter do on a memory line", "what-i-remember"},
		{"talk about something you remember about me", "what-i-remember"},
		{"why did my memories get merged", "what-i-remember"},
		{"does it clean up old memories", "what-i-remember"},
		{"why did it say superseded", "what-i-remember"},
		{"does it know if a memory actually helped", "what-i-remember"},
		// The contextual wave's own two limits: a forgotten line is not brought
		// back by the same evidence, and there is no team shelf to share one in.
		{"can a forgotten memory come back", "what-i-remember"},
		{"is memory shared with my team", "what-i-remember"},
		{"does a new team member see my project memory", "what-i-remember"},
		{"does the team manager get my remembered rules", "team-manager"},

		// The eleventh wave: the words are no longer only carried, they can be
		// SEARCHED. Somebody asking either of these is asking about the
		// conversation itself rather than about a task that ran, and the answer
		// is the page that names the tool — never the task history, which is a
		// record of work and not of what was said.
		{"what did we decide last week", "what-i-remember"},
		{"search my old conversations", "what-i-remember"},

		// The third wave: codeaf changing a person's own settings for them.
		// Both halves have to reach a page — that it can, and the rows where
		// it will not — because the second is the answer somebody gets when
		// they ask for the first and are refused.
		{"can you change my settings", "what-i-can-do"},
		{"set my daily budget to 5", "what-i-can-do"},

		// THE SPENDING WAVE, in the words of the person asking
		//. Money has one editor
		// and many doors, and every one of these is somebody standing at a
		// different door asking the same question.
		{"how do I remove the daily limit", "models-and-cost"},
		{"why did it stop and ask me about money", "models-and-cost"},
		{"what does per plan mean", "models-and-cost"},
		{"where do I set what codeaf may spend", "models-and-cost"},
		{"how much money can a task spend of its own", "models-and-cost"},
		{"why does the limit say no limit instead of $0", "models-and-cost"},
		{"I started a task after my dollar limit was spent and it still paid for a call", "models-and-cost"},
		// Issue #168: work a conversation started was on the machine's day figure
		// twice, and the person who notices is the one asking what their tasks
		// are costing.
		{"does the money on the status line include what my tasks are spending", "models-and-cost"},
		{"is a task's spend counted twice in my daily total", "models-and-cost"},
		{"how do I set a limit without opening settings", "commands"},
		// #1671: a daily limit and a conversation limit both apply, and the
		// person who raised the wrong one says the command does not work.
		{"my budget command doesn't work", "models-and-cost"},
		{"why is my conversation blocked", "models-and-cost"},
		{"I raised the budget but my conversation is still blocked", "models-and-cost"},
		{"conversation limit vs daily limit", "models-and-cost"},
		{"why won't you change my approval mode", "permissions"},
		{"why won't permissions show the rules on the machine I used with host", "running-on-another-machine"},
		{"did cache clean delete the cache on my laptop or the remote machine", "running-on-another-machine"},
		{"why didn't /crew pin change the crew on the remote machine", "running-on-another-machine"},
		{"why does remember over host not say whether memory is off", "running-on-another-machine"},
		{"does subharness know whether the remote machine has saved programs", "running-on-another-machine"},
		{"what does the indented part mean", "keys"},
		{"how do I see what codeaf did", "keys"},
		{"how do I keep everything expanded", "keys"},

		// The fifth wave: long-running commands. A person meets these at the
		// exact moment a build outruns its bound, so the answer has to be the
		// page and not the model's memory of what timeouts usually do.
		{"my command timed out was the work lost", "what-i-can-do"},
		{"does a command get killed when it takes too long", "what-i-can-do"},
		{"how do I send a running command to the background", "keys"},
		{"what does ctrl+g do", "keys"},
		{"tell me when the build stops changing", "what-i-can-do"},
		{"how do I know when something has finished", "what-i-can-do"},
		// The wave that made a watch's LAST tick wake the conversation. Both are
		// asked by somebody deciding whether they can walk away from a watch they
		// just started, which is the only reason to start one.
		{"will it tell me when the watch finishes if I walk away", "what-i-can-do"},
		{"does a watch wake the conversation or do I have to type first", "what-i-can-do"},

		// The streams wave. Every one of these was asked with a running job on
		// screen and a model that either could not see it or was burning turns
		// asking about it: the polling loop, the empty log, the search that
		// failed on every machine without ripgrep.
		{"does it poll a background job or does it get told", "what-i-can-do"},
		{"why is it running sleep and tail over and over", "what-i-can-do"},
		{"how does codeaf know a job finished", "what-i-can-do"},
		{"why is the job log empty while it is still running", "what-i-can-do"},
		{"how long does a command wait before it goes to the background", "what-i-can-do"},
		{"does grep work without ripgrep", "what-i-can-do"},
		{"can you search the code on a machine with no rg", "what-i-can-do"},

		// The sixth wave: work that went wrong quietly. Every one of these is
		// asked with a screen full of something that looks finished and is not —
		// a row still saying "running" long after anything was, a worker that
		// announced a file it never wrote, the same brief sent out again and
		// again — and the honest answer has to come off a page, because the
		// model's own account of what happened is exactly what was wrong.
		{"why does my run still say running", "adaptive-runs"},
		{"does an adaptive run survive a restart", "adaptive-runs"},
		{"what happens to a run if codeaf restarts", "adaptive-runs"},
		{"the run said it wrote a file but there is nothing there", "adaptive-runs"},
		{"why did it keep spawning the same worker over and over", "adaptive-runs"},
		{"why did it break my job into stages", "adaptive-runs"},
		{"why did it plan the whole thing again instead of just doing it", "adaptive-runs"},
		{"how does it know the work is too big for one worker", "adaptive-runs"},
		{"the run said the brief could not be written, what happened", "adaptive-runs"},
		// The run that had the answer and kept going, asked the two ways it was
		// actually reported: as time and money spent after the fact, and as the
		// word `partial` printed over tests that were green.
		{"why did it keep going after it had the answer", "adaptive-runs"},
		{"it said partial but the tests were green", "adaptive-runs"},
		{"it said done but never ran the tests", "adaptive-runs"},
		{"the request was met as stated", "adaptive-runs"},
		// A stopped run now answers the person's original list point by point.
		// These are the two ways the missing line was reported: asking what did
		// land, and naming the one item the old ending silently dropped.
		{"the run stopped early — which of the things I asked for did it actually do", "adaptive-runs"},
		{"it fixed three of my four and never said which one it missed", "adaptive-runs"},
		// And the same ending arriving the other way round: the work is done,
		// the checks are green, and the run reports a failure because the
		// worker's last call to the model never came back. Both are asked in
		// the words a person has in front of them — the exit code and the
		// provider's own sentence.
		{"it failed but the tests were green", "adaptive-runs"},
		{"the model dropped out after finishing", "adaptive-runs"},
		// A faulted review's new tail, asked by somebody reading the quoted
		// answer and by somebody comparing two unchecked endings.
		{"why does my unchecked line quote the model's reply", "adaptive-runs"},
		{"why do two unchecked runs end with different reasons", "adaptive-runs"},
		{"the retry died instantly but my fix is already on disk", "adaptive-runs"},
		{"why did it run the whole test suite when I asked about one package", "adaptive-runs"},
		{"why did it run the tests nine times", "adaptive-runs"},
		// A person reading a column of workers all called the same thing, and a
		// person watching a run that has not drawn anything yet. Both are asked
		// with the screen in front of them, in the words the screen gave them.
		{"why are all my workers called You are a", "adaptive-runs"},
		{"the sub task names are just the prompt", "adaptive-runs"},
		{"who names the workers under a run", "adaptive-runs"},
		{"what does forming the work mean", "adaptive-runs"},
		{"nothing happens for a minute after a run starts", "adaptive-runs"},
		// And a person reading a column of ids. These are asked with the ids
		// themselves in the question, because that is what the screen handed them.
		// And a person who came back to a conversation and looked at the column.
		// The rows are there now, settled — the question used to be about a
		// column that was empty, and it is still the question they ask.
		{"where did my run's rows go", "adaptive-runs"},
		{"my run disappeared from the task column when I switched away", "adaptive-runs"},
		{"do run rows come back when I reopen a conversation", "adaptive-runs"},
		{"my run's rows are called r1 r2 r3", "adaptive-runs"},
		{"why is a subtask called synth", "adaptive-runs"},
		{"the tasks under my run have ids instead of names", "adaptive-runs"},
		// The wall a run started from a terminal is given, asked the two ways
		// somebody meets it: typing a length of time with a unit on it, and
		// wanting to know how long the thing waits before it stops.
		{"can I pass 5m as the timeout to codeaf do", "adaptive-runs"},
		{"how long does codeaf do wait before the timeout stops it", "adaptive-runs"},
		// And a person standing over a headless run that ended wrong. Two of
		// these are asked in front of the evidence rather than about it: a
		// folder they did not expect, and a flag somebody told them about
		// afterwards. Only the third is the question the section was named for.
		{"keep the run's files", "adaptive-runs"},
		{"why is there a folder left behind after codeaf do", "adaptive-runs"},
		{"my headless run failed where is its record", "adaptive-runs"},
		{"what happens to a harness design if I restart", "saved-shapes-of-work"},
		{"does a design resume after a restart", "saved-shapes-of-work"},

		// The seventh wave, and it is written from one real report: a person
		// generated a book cover, got a row of text saying
		// `book/cover.jpg — 768×1376 jpeg, 776.9KB`, and could neither see the
		// picture nor find the file — the path was relative to a directory they
		// were not standing in. Pictures now draw themselves under the row, and
		// the path is absolute where they cannot. Both halves of what that
		// person then asked have to land on a page.
		{"why don't I see the image", "screen"},
		{"where did my generated image go", "screen"},
		{"you only gave me text, where is the picture", "screen"},
		// The eighth wave: the project's own record. The page holding it is
		// /history and it used to be /tasks, which collided with the three /task
		// rows that START work — so the words a person reaches for when they want
		// the record ("history", "old tasks", "previous sessions") have to land on
		// the pages that describe the page and the command, and never on the ones
		// about starting one.
		{"where is my task history", "tasks"},
		{"how do I see tasks from previous sessions", "tasks"},
		{"how do I search my old tasks", "tasks"},
		{"what did we do last week", "tasks"},
		{"is there a history command", "commands"},

		// These two are asked ABOUT THE PICTURE rather than about the screen, so
		// the making page is the right answer and says the same thing: the image
		// draws itself under the row, and the path it names is whole.
		{"can I see the picture you made without opening the row",
			"making-pictures-audio-and-video"},
		{"how do I find the file for the image you generated", "making-pictures-audio-and-video"},
		{"why is the picture you generated over --host not painted in my terminal", "making-pictures-audio-and-video"},
		// The step row names the image model behind the file, and opening the
		// step shows what was sent to it. Both are asked about the PICTURE — the
		// person is looking at a row in their transcript — so they land on the
		// making page rather than on the screen or the model pages.
		{"which image model drew this picture", "making-pictures-audio-and-video"},
		{"show me the prompt you sent to the image model", "making-pictures-audio-and-video"},
		// Written from a real run: twelve clips rendered in parallel with
		// nothing shared, stitched with a video-only crossfade — the person
		// asked all three of these, in these words, and the answers were
		// improvised because no page held them.
		{"can you make a 2 minute video", "making-pictures-audio-and-video"},
		{"why is the video you made not coherent", "making-pictures-audio-and-video"},
		{"the stitched video has no sound after the first clip", "making-pictures-audio-and-video"},
		{"keep the same character across the clips", "making-pictures-audio-and-video"},
		{"how long is the music you compose", "making-pictures-audio-and-video"},
		{"can you keep working while the music is composing", "making-pictures-audio-and-video"},
		// Written from the complaint that produced the quality section: renders
		// were landing generic and soft, and the person said it in these words.
		{"the image you made looks like generic ai slop", "making-pictures-audio-and-video"},
		{"can you make the video higher resolution", "making-pictures-audio-and-video"},
		// From the hero-image batch: eight models, one clichéd prompt, eight
		// copies of the same picture — a detailed prompt is not yet a
		// distinctive one.
		{"all the images you generated look the same generic style", "making-pictures-audio-and-video"},
		// The complaint survived the first fix: the render swapped palette and
		// metaphor and kept the genre's deepest habit anyway.
		{"why is everything you make glowing on a dark background", "making-pictures-audio-and-video"},
		// The cutting verb, asked the way people reach for it. The first three
		// are the same intention in three vocabularies — join, stitch,
		// concatenate — because which one somebody types is a coin toss and the
		// answer is one page either way.
		{"can you join two videos together", "making-pictures-audio-and-video"},
		{"stitch these clips into one video", "making-pictures-audio-and-video"},
		{"how do I concatenate the mp4 files", "making-pictures-audio-and-video"},
		{"add a soundtrack to this video", "making-pictures-audio-and-video"},
		{"put music under the video", "making-pictures-audio-and-video"},
		{"how long is this video and does it have sound", "making-pictures-audio-and-video"},
		{"get a still out of the video", "making-pictures-audio-and-video"},
		{"save the last frame of the clip", "making-pictures-audio-and-video"},
		// And the two limits people meet: the machine without the binaries, and
		// the edit this verb deliberately does not do.
		{"do you need ffmpeg installed", "making-pictures-audio-and-video"},
		{"can you edit video without a video model", "making-pictures-audio-and-video"},

		// The eighth wave, written from the complaint that produced the
		// feature: file paths in a reply looked like text, cmd-click caught
		// half of a wrapped one, and nothing said they were clickable at all.
		// A person meets this holding a mouse, so the words are the ones they
		// would say out loud.
		{"can I click a file path to open it", "screen"},
		{"how do I open a file from the chat", "screen"},
		{"why is a path underlined", "screen"},
		{"cmd click on a file name does nothing", "screen"},
		{"why is this file path not clickable", "screen"},

		// The ninth wave, from two things a person did with the landed build.
		// Clicking an old task only tagged it in the message box, when what they
		// meant was "let me in" — so the words for going into finished work have
		// to reach the page that now has a card behind them. And a column closed
		// with ctrl+g used to leave nothing on the frame at all, so the words
		// somebody says when a panel they can no longer see has gone have to
		// reach the page that says where it went.
		{"how do I see what an old task did", "tasks"},
		{"open a past task", "tasks"},
		{"my task correction is sending or has no answer", "reading-a-task-page"},
		{"retry a task correction without sending it twice", "reading-a-task-page"},
		{"close the window while a correction is pending", "reading-a-task-page"},
		{"switch conversations while a task correction is sending", "reading-a-task-page"},
		// "read a finished task's report" is deliberately NOT pinned here. It is
		// the same question from the other side — a report is a thing a task
		// WRITES — and it lands on how-tasks-run, whose own section now names the
		// card and says where to open it. Retrieval was right and the page was
		// missing a sentence.
		{"the task bar disappeared how do I get it back", "tasks"},
		{"how do I bring back the right sidebar", "tasks"},

		// The tenth wave, from three things a person hit in one sitting. Two are
		// about a key that is bound and never arrives — the answer is which
		// terminal they are in, and it has to come off a page rather than out of a
		// model that will happily invent a setting. The third is asked looking at a
		// roster row whose name they did not write, and the honest answer is that a
		// model wrote it, on purpose, out of the call that was already running.
		{"delete a whole line", "keys"},
		{"cmd backspace does nothing", "keys"},
		{"why does my task have a weird name", "tasks"},
		{"who decides what my task is called", "tasks"},
		// The naming wave. A row that shows a path or the front of somebody's
		// sentence is the thing people actually see, and they say it in the words
		// of what is on screen — a folder, a file path, "the first few words" —
		// long before they would say "title".
		{"my task is named after a folder path", "tasks"},
		{"the task on the right is called /var/folders", "tasks"},
		{"why is the task named the first few words of what I typed", "tasks"},
		{"the name on the task changed by itself a few seconds later", "tasks"},
		{"can I give a task a short name", "tasks"},
		// V6: The proposal hold and bare-no wording are retrievable in the exact
		// words a person uses after an unwanted auto-start.
		{"the task started before I could say no", "tasks"},
		{"I typed no and it started anyway", "tasks"},
		{"how do I stop a proposed task from starting", "tasks"},
		// And the wait itself: it used to sit there dead, so the words somebody
		// says while looking at it have to reach the page that says it is alive.
		{"is it stuck on shaping the brief", "tasks"},
		// And the shaping call that was cut: the one dim line under the started
		// row is the whole of what a person has to go on, so they type it back
		// verbatim, or they describe what they noticed — a task that started on
		// their own sentence with nothing added to it.
		{"why does my task say brief kept as you wrote it", "tasks"},
		{"my brief was not shaped", "tasks"},
		// The proposal's own forming card is a different block from `/task`'s
		// shaping line. Its still head mark is deliberate; the row below must move.
		{"the proposal card is frozen", "tasks"},
		{"the forming card is not moving", "tasks"},
		// The wait a person can now see into: the preview row under the phase
		// row, asked the three ways somebody meets it — wanting it, describing
		// it, and asking what the extra line is.
		{"can I see the brief while it is being written", "commands"},
		{"what is the line under shaping the brief", "commands"},
		{"several tasks forming at once", "commands"},
		{"why is the line under shaping the brief in italics", "commands"},

		// The answer that gets moved because it ran long. People meet this as a
		// line that appeared under a reply they were reading, so they say it back
		// in the words of the line and in the words of what it did to them: the
		// answer stopped, and something started instead.
		{"why did it say this is running long", "tasks"},
		{"it stopped answering and started a task instead", "tasks"},
		{"my answer was moved to a task", "tasks"},
		{"how long can one answer go before it hands the work over", "tasks"},
		// And the version of it where almost nothing went with the work: the
		// second model could not write the brief, so the task started on the
		// person's own message alone and the line said so.
		{"why did my task start with just my message and nothing else", "tasks"},
		{"the brief could not be written for my task", "tasks"},
		// And the reading of that line that is not a wire failure at all: no model
		// is configured for the reader or the writer, which is a row nobody wrote
		// rather than a provider that went quiet (#443).
		{"what does no second model is set mean", "tasks"},
		// And the case where it must NOT happen: a turn whose whole remaining
		// work is waiting on pieces it already handed out. People meet this as
		// the junk task that appeared while they were watching, and as the
		// question of why the same turn no longer produces one.
		{"it made a task out of me waiting for the other pieces", "tasks"},
		{"does watching a running task count towards moving my answer", "tasks"},

		// And the other end of the same meter: a reply that STOPPED before the
		// question was finished. People meet this as the dim line that said the ask
		// is not finished, or as the thing they noticed happening without them —
		// and the ones who meet it before it fires ask the question that names the
		// old defect, which is why it stopped with the job half done.
		{"the ask is not finished carrying on", "tasks"},
		{"it carried on over a finished task with green checks", "tasks"},
		{"it kept saying the ask was not finished over a done task", "tasks"},
		{"my reply stopped halfway through what I asked for", "tasks"},
		{"it said it would do the rest and then stopped", "tasks"},
		{"why did it keep going without me after it finished answering", "tasks"},
		{"does it check whether my question is actually done", "tasks"},

		// The eleventh wave, from the one state people found genuinely stuck: a
		// task that lands "needs your look" and sits there. Three questions get
		// asked in front of it — what am I supposed to do, what does each answer
		// do, and can you just decide — and a fourth is asked about a family, when
		// somebody notices they are not being asked about the pieces.
		{"why is the task waiting for me", "tasks"},
		{"finished but needs your look", "tasks"},
		{"how do I accept a task", "tasks"},
		{"can the chat decide on its own", "tasks"},
		{"stop asking me about tasks", "tasks"},
		// THE TASK-STATES WAVE. Three tiers replaced five surfaces' private
		// vocabularies, and every word somebody used to read is now something
		// else: `needs your look` became `your call`, `failed` became
		// `incomplete` with a reason, and `check again` and `decide these for me`
		// left the answers row. These are the questions asked in front of the new
		// words by somebody who has never read the design.
		{"what does your call mean", "tasks"},
		{"what does the question mark on a task mean", "tasks"},
		{"why does it say incomplete", "tasks"},
		{"what does incomplete mean vs stopped", "tasks"},
		{"the task has a conflict", "tasks"},
		{"what does resolve it mean on a task card", "tasks"},
		{"why did it stop asking me about a task", "tasks"},
		{"why is there no check again button", "tasks"},
		{"does saying looks good accept the task", "tasks"},
		// And the two halves of the auto-settle floor, which are the same
		// question asked before and after somebody notices the chips are gone.
		{"it says codeaf is deciding", "task-rooms-after-restart"},
		{"how do I take a task back", "tasks"},
		// And the third: closing codeaf ends the turn it was deciding in, so the
		// question is the person's again when they come back to it.
		{"who decides a task after a restart", "task-rooms-after-restart"},
		// The other end of the same impatience: not "decide for me" but "give me
		// longer to speak up", which is a row in the settings panel and a page
		// that has to name the right tab of it.
		{"where is the setting for how long a proposal waits", "tasks"},
		// And the same state met from inside the task's room, where the conversation sat
		// with `look it over` on the roster and nothing to press on the page.
		{"how do I approve a task", "tasks"},
		{"task needs my look but there is no button", "tasks"},
		{"accept a finished task", "tasks"},
		{"can I accept the task from inside the room", "tasks"},
		{"why am I not being asked about the sub tasks", "how-tasks-run"},
		// And the same family, asked by somebody who now CAN see the demand and
		// wants to know whether they are allowed to answer it yet. The fold used
		// to be a mute, and both of these were answered "no" by a page that was
		// describing a build nobody runs any more.
		{"can I accept a sub task before its parent finishes", "how-tasks-run"},
		{"does a sub task ask me for a look while the parent is running", "how-tasks-run"},

		// The twelfth wave, from the key that stopped doing what the habit
		// expects: ctrl+c no longer leaves on one press. Every one of these is
		// asked with a terminal that did not close, and the answer — press it
		// twice, inside a second and a half — has to come off a page rather than
		// out of a model that will confidently say one press quits.
		// The thirteenth wave: asking the record. Every task leaves a journal of
		// what it actually did, and the chat reads it to answer why a piece of
		// old work went the way it did — so the words somebody says in front of a
		// landed task they do not understand have to reach the page that says
		// this is a question they may simply ask.
		// Continue is a verb on a settled task, not a narration and not a new
		// proposal. People say the number they saw on the roster; the page has
		// to name those words, and the honest miss when this conversation
		// never held that graph.
		{"continue task 1", "tasks"},
		{"keep going on task 4", "tasks"},
		{"can I continue a task from another conversation", "tasks"},
		{"No task 1 in this project", "tasks"},

		{"why did the auth task pin the clock", "tasks"},
		{"what exactly did that task change", "tasks"},
		{"can I ask you about old work", "tasks"},
		{"how do I find out what a task actually did", "tasks"},

		// The fourteenth wave: the preflight warning. It is the first thing on
		// this surface that says something about ANOTHER window while you are
		// deciding about your own work, so a person meets it having never been
		// told the feature exists — and the words they reach for are about the
		// warning, not about the machinery behind it.
		// Division: the wave that let a single worker discover its work is wider
		// than one pair of hands. People ask about it in the words they watched
		// happen — "it split itself", "why are there suddenly three of them".
		{"my task split itself into parts", "tasks"},
		{"why did one task turn into several workers", "tasks"},
		{"can a task divide its own work when it turns out to be too big", "tasks"},
		{"what decides whether work gets split", "tasks"},
		// And the pin the width floor moved onto. On 2026-09-02 a designed
		// experiment took that floor out of the default, so the two questions
		// people now bring are the one asked by somebody who WANTS the splitting
		// ("can I make it always split the work") and the one asked by somebody
		// who did not expect it ("why did it split my task into parts") — the
		// second of which nobody asked while a floor was refusing most of them.
		{"can I make it always split the work", "tasks"},
		{"why did it split my task into parts", "tasks"},
		// And the refusal a person meets in the transcript rather than in a
		// design: the split did not happen because two of the parts wanted the
		// same file. The words are the ones they read there.
		{"why was the split refused because two parts wanted the same file", "tasks"},
		// And the three ways somebody asks WHICH of a part's files were even
		// weighed. A brief names everything a part reads; only the
		// done-condition says what it owns, and a person who has just had a
		// split refused reads the two as the same list until the page says
		// otherwise.
		{"what makes a part own a file, its brief or its done-condition", "tasks"},
		{"two parts both mention the same file in their briefs, is that an overlap", "tasks"},
		{"can two parts read the same shared file", "tasks"},
		// And the other half of the same refusal, which a person meets as parts
		// that were told to run the SAME check: a done-condition every part
		// shares is a file every part owns, so nothing can be divided (#569).
		// These are the words they type after reading that.
		{"two parts told to run the same check", "tasks"},
		{"the parts all had the same done-condition and it would not split", "tasks"},
		{"each part should only check its own files", "tasks"},
		{"it refused the split because the parts share a check", "tasks"},
		// Several things at once: a person meets this as one reply doing several
		// things, and what answers it is the task that hands its own parts out.
		{"can you work on several parts of my answer at once", "tasks"},
		// And the half of division a person meets from the other side: they walk
		// into the parent's room, type, and the page does not move — because the
		// task is waiting on its own pieces and their line is what wakes it.
		{"I typed into a task and nothing happened", "tasks"},
		{"my task is waiting on its pieces", "tasks"},
		{"why did it warn me about another window", "tasks"},
		{"two windows working on the same files", "tasks"},
		// And the two navigation questions the same page now answers. The first
		// is asked in front of a row noted `another window`, which used to answer
		// nothing at all when it was pressed; the second by somebody whose page
		// opened work they did not aim at, which is what a number alone bought.
		{"the task is running in another window can I open it", "tasks"},
		{"two tasks numbered 7", "tasks"},
		// And the one a person asks about a mark they cannot read: the per-task
		// shape-and-colour alphabet is gone, and the page has to say so or the
		// chat will go on describing it from a version that no longer exists.
		{"what is the diamond symbol next to each task", "tasks"},

		// AND THE ONE THE USER ASKED, in their own words: the column of
		// work on the right, and a press on it that opened nothing. Three cells
		// answered a click and changed nothing on screen — the seam at a width
		// with no wider tier, the state glyph on a row that could fold, and every
		// row of the frame under the column's last one. Somebody meeting any of
		// them asks about the sidebar, not about a fold.
		{"the tasks on the right side I am unable to open it", "tasks"},
		{"clicking a task in the sidebar does nothing", "tasks"},
		{"what happens if I double-click a task in the sidebar", "tasks"},
		{"I click a task on the right and the list jumps instead of opening", "tasks"},
		{"how do I open a task from the column on the right", "tasks"},
		// And the two organising questions behind it, asked of the same column.
		{"why is there no diamond on the sidebar tasks", "tasks"},
		{"can I click the left edge of the task column", "tasks"},

		// And the question the division road left standing on the other page.
		// A run used to be what broad work reached for; a chat turn cannot open
		// one at all now, and somebody who expected a planner and watched one
		// worker start asks it in front of that worker.
		{"should this be an adaptive run or one worker", "adaptive-runs"},
		{"why didn't you start an adaptive run for this", "adaptive-runs"},
		{"when do you use a run instead of a task", "adaptive-runs"},
		{"how do I start an adaptive run", "adaptive-runs"},

		// And the door that closed after them: the typed cue. Somebody who
		// learned the words asks in the words they learned, and the page has to
		// say the absence out loud — there is nothing to refuse them with.
		{"I typed orchestrate and it just answered me", "adaptive-runs"},
		{"what words open an adaptive run", "adaptive-runs"},
		{"can I still type orchestrate to start a planned run", "adaptive-runs"},

		// The doors that have nobody in front of them. Somebody wiring codeaf
		// into a script asks the first two before they have run anything; the
		// second two are asked afterwards, with the terminal still on screen —
		// one at the flag list they are choosing from, one at the last line the
		// run printed, which is the only line a person cannot read the exit code
		// off.
		{"how do I run codeaf without the screen", "adaptive-runs"},
		{"run one task from a script", "adaptive-runs"},
		{"what flags does codeaf do take", "adaptive-runs"},
		{"what does the last line of codeaf do mean", "adaptive-runs"},
		{"the plan said not settled, what do I do", "adaptive-runs"},
		// And the door below that one: a single worker with no plan behind it,
		// asked either by its name or by what it does.
		{"what is codeaf exec for", "adaptive-runs"},
		{"run one worker with no plan", "adaptive-runs"},

		// The one-road wave: work now STARTS on its own after a words-only turn,
		// with a line on the transcript and no card to answer. Every one of these
		// is asked by somebody looking at a task they did not ask for, in the
		// words the transcript handed them.
		{"why did a task start on its own", "tasks"},
		{"this looked like work so task started", "tasks"},
		{"codeaf started work I did not ask for", "tasks"},
		{"how do I stop it starting tasks by itself", "tasks"},
		{"what happened to the card asking whether to run it", "tasks"},
		// The spawn floor: a one-command ask that used to become a task and
		// drop the deliverable. Asked in the words the person typed.
		{"why did commit become a task", "tasks"},
		{"undo started a task", "tasks"},
		{"fix this one line became a task", "tasks"},

		// The quick task, asked the ten ways
		// somebody meets it. Nobody types the word `quick_task`: they describe
		// the shape of what they wanted or read the row back off the screen, so
		// each probe is the sentence somebody actually says at the surface —
		// the one that asks for the road, the one that reads the row, the one
		// that reads the waiting line, and the four limits they run into.
		{"can you do something quickly without making a branch", "tasks"},
		{"start a small task in this folder", "tasks"},
		{"do it here instead of on a branch", "tasks"},
		{"is there a slash command for a quick task", "tasks"},
		{"what does quick mean next to the task", "tasks"},
		{"what does 2/4 mean on a task row", "tasks"},
		{"why did it say waits for task 5", "tasks"},
		{"why is one task waiting for another to finish with a file", "tasks"},
		{"can I add a step to a running quick task", "tasks"},
		{"how do I tick off an item myself", "tasks"},
		{"I stopped a quick task and there is no branch", "tasks"},
		{"the quick task left the file half written", "tasks"},
		{"does a quick task get checked", "tasks"},
		{"why did it make a quick task instead of a real one", "tasks"},
		{"can a quick task start another quick task", "tasks"},
		{"a quick task appeared under my task", "tasks"},
		// AND WHAT IS THERE WHEN THEY COME BACK TOMORROW. Asked by somebody who
		// reopened a conversation that had run four quick tasks in it and found
		// the whole task column empty — every row, not only the quick ones —
		// because a quick task is written down with no `DONE WHEN` and the check
		// that read the record back refused the file whole over it.
		{"I reopened the conversation and the task column is empty", "tasks"},
		{"all my tasks disappeared after a restart", "tasks"},
		{"does a quick task come back after I close codeaf", "tasks"},
		{"does a quick task resume when I reopen the conversation", "tasks"},
		{"codeaf was killed while a command was running, will it run again when I come back", "sessions-and-rewind"},
		{"I killed codeaf and a command it started is still running", "sessions-and-rewind"},
		// The sixteenth wave, and every one of these is a real model choosing
		// wrongly before the wording was fixed: a READ-ONLY survey that got a
		// branch, a quick task cut at twenty files that ran out of rounds, and
		// three independent pieces done one after another when they could have
		// gone at once (docs/changes/unreleased).
		{"I asked for a survey and it made a full task with a branch, why", "tasks"},
		{"when do you use quick tasks instead of a task", "tasks"},
		{"how many files should one quick task cover", "tasks"},
		{"a quick task stopped saying out of rounds", "tasks"},
		{"why did it start three quick tasks at once", "tasks"},
		{"why did it stop instead of waiting for the quick tasks", "tasks"},
		// And the other end of the same day: the task finished, and the reply
		// that was delivering its work became a second task with none of the
		// first one's staged files. Asked by somebody looking at the commit
		// they never got.
		{"it started another task while integrating", "tasks"},
		{"my cherry-pick became a task", "tasks"},
		{"the commit after the task finished never happened", "tasks"},

		// And the shape that reads strangest of all, because the reply had
		// already started: a reply can stop halfway and hand itself over, when a
		// second model reads what is left of it and finds independent parts.
		// Somebody watching that happen asks about the half-answer, not about a
		// judge — and they say the line back in its own words.
		{"this has parts handing it to a task", "tasks"},
		{"a quick task took over my answer", "tasks"},
		// The promotion wave of 2026-09-11: the turn is told and decides, the
		// ceiling is a runaway net, and what takes the work opens on the work.
		{"why did it stop reading and start a task", "tasks"},
		{"can it keep what it read", "tasks"},
		{"why did it not become a task", "tasks"},
		{"why was there no copy of the folder", "tasks"},
		{"why did it hand my answer to a team", "tasks"},
		{"it started answering and then handed the work over", "tasks"},
		{"why did my reply stop halfway and become a task", "tasks"},

		// The fifteenth wave: the crew that looks like it did nothing. `/crew pin`
		// moves the next task's seat — and the model on the status line does not
		// move, because that one is the CONVERSATION's and the crew never touches
		// it. So a person reads the confirmation, looks at a frame that says
		// exactly what it said before, and asks these in front of it.
		{"I changed the crew but the model didn't change", "models-and-cost"},
		{"why does the bottom still show the old model after /crew", "models-and-cost"},
		{"does /crew change the model I'm talking to", "models-and-cost"},
		// The crew picked per task: the person meets a model they never named on
		// a task's crew line and asks where it came from.
		{"why is my task running on a model I did not pick", "models-and-cost"},
		{"which model does a task run on", "models-and-cost"},
		// The same crew question asked from outside the conversation, by
		// somebody whose runs happen with nobody watching.
		{"what models does a headless run use", "models-and-cost"},
		// The panel and its shortcuts, asked the ways the panel invites.
		{"does /crew change my chat model", "models-and-cost"},
		{"why did my model not change", "models-and-cost"},
		{"how do I pin the checker", "models-and-cost"},
		{"what is the daily cap on the crew", "models-and-cost"},
		{"what does /redo stronger do", "models-and-cost"},
		{"my old crew preset is gone", "models-and-cost"},

		{"how do I quit", "keys"},
		{"how do I exit codeaf", "keys"},
		{"how do I close codeaf", "keys"},
		{"ctrl+c didn't quit", "keys"},
		{"why doesn't ctrl+c close it", "keys"},
		{"if I quit codeaf while a task is splitting into child work does it all stop", "keys"},

		// The sixteenth wave: the reply that came apart. A real conversation on
		// 2026-08-20 watched deepseek-v4-pro collapse twice at 150k tokens —
		// paragraphs of mixed-alphabet soup, then several thousand repetitions of
		// one line — and both were recorded and re-sent. codeaf now cuts a reply
		// like that, drops it everywhere including the screen, and asks again. So
		// a person watches an answer they were reading VANISH, sees words they
		// have never seen before in its place, and asks these. The two halves are
		// on two pages on purpose: what is on the screen is the screen's, and what
		// the model did is the model's.
		{"why did the reply restart", "screen"},
		{"it says trying again", "screen"},
		{"where did the answer that was on screen go", "screen"},
		{"the text it was writing disappeared", "screen"},
		{"stuck on waiting for the model", "screen"},
		// THE PHASE CLOCK (internal/tui3's phase.go). The connection now says which
		// of its own slownesses a request is in, so the questions people ask while
		// nothing is arriving have a page with the exact words on it. The last two
		// are the reported defect itself: a stalled reasoning pass that said
		// nothing but "still working", and no sense of when anything would be done
		// about it.
		{"what is it doing right now", "screen"},
		{"it says thinking and nothing is on the screen", "screen"},
		{"what does first word mean while it is waiting", "screen"},
		{"how long until it gives up on this one", "screen"},
		{"what does still working mean", "screen"},
		// AND THE STAGE THAT LASTS. A reading between rounds can run for minutes,
		// and until the beat was written the line went blank after fifteen
		// seconds while the work carried on — so these are asked in the words of
		// somebody watching that happen, and in the word the line now wears.
		{"what does taking stock mean", "screen"},
		{"the status line went blank while it was still working", "screen"},
		{"does a slow stage stop being shown", "screen"},
		// AND WHAT RUNS BEFORE THE ANSWER, which is the question the pre-turn gate
		// left a person no way to ask. `preparing saved context` used to be on the
		// screen for a measured four seconds before the first token of every
		// message; it is gone, the readings run beside the answer, and somebody who
		// remembers the wait — or who is simply asking why a reply takes as long as
		// it does to start — asks one of these.
		{"what happens when I send a message", "screen"},
		{"what runs before my answer", "screen"},
		{"why is it slow before it starts answering", "screen"},
		{"does anything run before the model is asked", "screen"},
		{"what does checking whether this is safe to run mean", "screen"},
		// THE ANSWER HIERARCHY (internal/tui3's hierarchy.go). A turn's narration
		// now recedes into the work column at a quieter shade and only the block
		// the turn ended on is drawn as the answer, so somebody looking at a reply
		// half in one tier and half in another asks the first three of these — and
		// somebody who pressed esc and watched nothing turn into an answer asks the
		// last two. They are the screen's, because every word of the question is
		// about what is on it.
		{"why is part of the reply grey", "screen"},
		// #225: the surface being unsure what the final answer is, in the three
		// shapes it was reported in — an answer filed as thinking, a `<think>`
		// tag typed into the reply, and a reply that stayed raw until the next
		// question was asked.
		{"why did my answer show up as thinking", "screen"},
		{"the model thought and never answered", "screen"},
		{"why is there a <think> tag in my answer", "screen"},
		{"the reply stayed raw until I asked something else", "screen"},
		{"the reply pops in as a block instead of streaming smoothly", "screen"},
		{"why does the text jump", "screen"},
		{"the answer arrives as a blob of text", "screen"},
		{"why do the tokens on the status line jump instead of counting up", "models-and-cost"},
		{"why is some of the answer dimmer than the rest", "screen"},
		{"where is the actual answer in all this", "screen"},
		{"I stopped it and the text stayed grey", "screen"},
		{"nothing became the answer after I pressed esc", "screen"},
		// A SENTENCE TYPED INTO A TURN THAT WAS ALREADY RUNNING, asked the five
		// ways people meet it: seeing the row and not knowing what drew it,
		// seeing the word beside it, and — the ones that matter most — looking for words that
		// left the question they were aimed at. Every one of them is about what
		// is on the screen, so every one of them is the screen's.
		{"what is the line under my message", "screen"},
		{"why is there a corner glyph under what I typed", "screen"},
		{"what does steering next to my correction mean", "screen"},
		{"where did my correction go", "screen"},
		{"I typed something while it was working and it disappeared", "screen"},
		{"the model was printing garbage", "models-and-cost"},
		{"the reply came back as gibberish", "models-and-cost"},
		{"it started repeating the same line over and over", "models-and-cost"},
		// 2026-09-01: a screen full of the model's own think-closer, stopped
		// by hand. Asked as what was on the screen, as what happened to it
		// after the stop, and as the question about the thinking pass.
		{"the reply was just </think> repeated over and over", "models-and-cost"},
		{"I stopped it while it was printing garbage, is that still in the conversation", "models-and-cost"},
		{"does it watch the thinking for repetition too", "models-and-cost"},
		// The same stop asked by somebody who did NOT know the reply had come
		// apart: they pressed a key and their text went, so they ask what took
		// it and where it went, in the two spellings of that key.
		{"why was the text deleted when I pressed escape", "models-and-cost"},
		{"where did the reply go after I hit esc", "models-and-cost"},

		// The 2026-08-31 incident, asked the ways a person describes what they
		// saw: a serving endpoint leaked the model's own tool grammar as text,
		// and the screen filled with markup instead of an answer.
		{"the screen filled with weird tokens instead of an answer", "models-and-cost"},
		{"the reply was full of tool markup and angle brackets", "models-and-cost"},
		{"the model kept writing its own internal markup", "models-and-cost"},

		// The 2026-09-10 incident, asked the ways a person describes what they
		// saw: one 502 and three 429s inside seventy-five seconds ended a turn
		// while a second model in the same session answered everything put to
		// it. They ask about the status codes they saw, about the models they
		// wrote down and were never asked, and about the turn that simply died.
		{"I keep getting 429 and my turn just died", "models-and-cost"},
		{"does a rate limit reach my fallback models", "models-and-cost"},
		{"the model kept refusing and codeaf moved to another one", "models-and-cost"},
		{"why did my turn give up when another model was working fine", "models-and-cost"},
		{"the request failed asking again over and over", "models-and-cost"},

		// /model while a task runs: the task keeps its model, and the person
		// who watched the old voice continue asks why.
		{"I changed the model but my task is still on the old one", "models-and-cost"},
		{"does /model change the model my running task uses", "models-and-cost"},
		{"why does the via name keep changing on the model list", "models-and-cost"},
		{"why does the model picker keep jumping", "models-and-cost"},
		{"how do I turn off the reply guard", "models-and-cost"},
		{"the model stopped answering halfway through", "models-and-cost"},
		{"was I charged for a reply that got cut off", "models-and-cost"},
		// Asked from a bill rather than from a screen: a cost autopsy found one
		// turn hopping across six endpoints, each hop paying full price for a
		// context the last endpoint already had. Both halves of that are things
		// somebody asks — the money, and the hopping.
		{"why does the same conversation suddenly cost more", "models-and-cost"},
		{"does it keep the prompt cache warm", "models-and-cost"},
		{"why did old tool results turn into pointers during one long answer", "models-and-cost"},
		{"what does folded results tokens mean", "models-and-cost"},

		// The effort ladder. One dial with five rungs under a default of `auto`,
		// so every question about it is asked in the words somebody uses for the
		// *feeling* they want: a deeper answer, a faster one, a model that is
		// thinking too long for what they asked. The last two are asked by
		// somebody who has met a rung name in the settings row and wants to know
		// what it costs them.
		{"how do I make it think less", "models-and-cost"},
		{"is there a command for the effort level", "models-and-cost"},
		{"how do I make it think deeper", "models-and-cost"},
		{"how do I get faster answers from the model", "models-and-cost"},
		{"what does xhigh mean", "models-and-cost"},
		{"what is the default reasoning effort", "models-and-cost"},
		{"does the thinking level stick after a restart", "models-and-cost"},

		// Sampling is the provider's own dial on every call, so it is asked
		// about in the API's own words — temperature, top_p — and as the
		// creativity knob a person from another tool went looking for.
		{"what temperature do you use", "models-and-cost"},
		{"can I change the sampling settings", "models-and-cost"},

		// And the CONVERSATION's own rung, which is a cell on the seam, a chord
		// and a command rather than a setting — so it is asked about as a thing
		// on the screen ("what is that symbol above the box") and as a key
		// somebody pressed by accident, neither of which reaches a page about
		// models and cost. The last three are the doors that landed with the
		// move onto the seam: the command, the rung typed straight in, and the
		// press somebody tried because the model beside it is pressable.
		{"what is the chip above the message box", "keys"},
		{"what does ctrl+v do", "keys"},
		{"what does opt+e do", "keys"},
		{"what does alt+e do", "keys"},
		{"how do I make this one chat think harder", "keys"},
		{"set effort to max", "keys"},
		{"can I click the thinking level", "keys"},
		// And the word the cell says before anybody has dialled anything, which
		// is what a shipped install draws — asked first by somebody reading it
		// off the screen for the first time, and then by somebody who dialled a
		// rung and wants the shipped state back. The wheel reaches `auto` since
		// 2026-09-15, and the last two are the questions somebody asks while
		// walking it: whether pressing on past `max` is the way back, and what
		// the word means when the cell keeps a rung after it is cleared.
		{"what does auto mean next to the model", "keys"},
		{"how do I put thinking back to auto", "keys"},
		{"does the thinking cycle go back to auto", "keys"},
		{"I cleared the thinking rung and it still says high", "keys"},

		// The eleventh wave: what a conversation leaves behind to happen later.
		// Every one of these is said in the ordinary words somebody uses when
		// they are NOT asking for work now, which is the whole recognition
		// problem: "run the tests" is a turn, and "run the tests whenever I push"
		// is one of these. They were the standing side's and are AUTOMATIONS'
		// since 2026-10-10 (automations.md) — and the honest answer to the
		// closed-terminal question changed with them: an automation runs only
		// while a codeaf window is open.
		{"remind me at 6 to leave", "automations"},
		{"tell me when ci goes red", "automations"},
		{"can you run something every monday morning", "automations"},
		{"does it keep working when I close the terminal", "automations"},
		{"how do I stop a reminder", "automations"},
		// A change refused at save time, and a finished reminder renamed: asked
		// by somebody who moved a reminder and found it still finished.
		{"I moved my reminder later but it still says finished", "automations"},
		{"why was my change to the reminder not saved", "automations"},
		{"can I rename a finished reminder", "automations"},
		// The two clocks, asked apart: how often a watch looks, which is its own
		// rhythm now rather than one figure for everything, and the rhythm
		// somebody names when they want the thing to stop.
		{"how often does my watch check", "automations"},
		{"stop the thing that runs every hour", "automations"},
		// Asked by somebody who has not set a key yet and wants to know whether
		// anything is happening in the meantime. A reminder needs no model; a
		// watch's every look ends `couldn't check` until there is a key.
		{"does the background check run before I set an API key?", "automations"},
		// The eleventh wave: the ambient side arriving on home. Each of these is
		// asked by somebody LOOKING at a row they did not expect — a glyph they
		// have not met, a segment at the foot of the frame, a card that appeared
		// mid-conversation — so the words are the ones they would say out loud
		// about what is in front of them.
		{"what is the little circle row on home", "home"},
		{"how do I pause a reminder", "home"},
		{"what does keeping an eye on 2 mean", "home"},
		// The twelfth wave: the cursor on a PROJECT rather than on one of its
		// chats. Both of these are asked while looking at a name with a card
		// beside it, and neither of them is a question about one conversation.
		{"what does the right side show for a whole project", "home"},
		{"how many conversations does a project have", "home"},
		// The eleventh wave: the errand you say from home. Every one of these is
		// asked with home on screen and a sentence half typed, and the honest
		// answers — that there is a second row, that the exchange is stored
		// somewhere home does not list, and how to turn it into an ordinary
		// conversation — are all on one page.
		// The twelfth wave: what the card actually does while somebody is
		// reading it, and where an errand said at home leaves its record. Both
		// were asked by the first person to use this, and the corpus answered
		// the first one wrongly — it described a countdown that is now gone.
		{"how long do I have to answer the card", "automations"},
		{"where is the record of a reminder I made from home", "asking-from-home"},
		// Asked in a person's own words after they met their first card and
		// could not see a way out of it, could not tell what the options meant,
		// and expected to be able to change what they were being shown. The card
		// they meet now is an automation's, and its answers are `1 Save`,
		// `2 Save and run it now`, `0 Don't save` and `o Change…`; the old
		// standing card's words are answered where automations.md says what
		// became of them.
		{"how do I cancel this card", "automations"},
		{"I don't understand these options", "automations"},
		{"what does just once mean", "automations"},
		{"what kind of standing card is this", "automations"},
		{"why did it say the reminder was never set up after I said just once", "automations"},
		// A rule's reach is the memory's own — this project, or everywhere when
		// it is typed on home — and there is no narrowing an automation.
		{"can I change everywhere to just this project", "what-i-remember"},
		// The twelfth wave: answering a question from home. Both are asked by
		// somebody looking at a `▲` row and wondering whether they have to walk
		// to the terminal it belongs to — which, for the ordinary answers, they
		// no longer do.
		{"can I approve a command from home", "home"},
		{"how do I answer a question in another window", "home"},
		{"continue this chat in another terminal", "home"},
		{"move the conversation to this window", "home"},
		{"it says open in another window", "home"},
		// The self-collision wave: the user’s own two sentences on the day a
		// plain launch was refused by the engine that was holding the
		// conversation. The first is what the screen said; the second is what
		// actually happened next.
		{"I opened codeaf and it said open in another window", "home"},
		// The transfer wave: every state of a move, asked the way somebody
		// staring at one asks it. The first is the report's own complaint —
		// nothing appeared to happen — and the rest are the states that used to
		// be silent.
		{"why is moving a conversation so slow", "home"},
		{"it says coming here and nothing happens", "home"},
		{"that window did not answer", "home"},
		{"I pressed enter to move a chat and nothing happened", "home"},
		{"how do I cancel moving a conversation here", "home"},
		// And the card the first enter raises now, asked the two ways somebody
		// meets it: they pressed enter twice and nothing moved, and they want
		// the key that does move it.
		{"I pressed enter twice on the held row and it did not move", "home"},
		{"move this conversation here what do I press", "home"},
		// And the resting row's own words, which is where somebody looking at
		// `another window` starts: they are staring at a margin, not at a card.
		{"the row says another window, how do I get it back", "home"},
		{"how do I bring a conversation back to this window", "home"},
		// The move wave: the conversation lives in the engine, so a second
		// terminal opens it rather than asking anybody for it. The first two are
		// the user’s own words on the day the old road waited ten minutes.
		{"why does moving a conversation here take so long", "home"},
		{"it is still running in the other shell can I bring it here", "home"},
		{"the row says open in the engine", "home"},
		{"what happens to the other terminal when I open the conversation here", "home"},
		{"can I set a reminder from home", "asking-from-home"},
		{"what is ask here", "asking-from-home"},
		{"where did that exchange go", "asking-from-home"},
		// Both written from one person's first run of `ask here`: the pane took
		// the keyboard and they could not find the way out of it, and a click on
		// a row lit the row up without moving the keyboard with it.
		{"how do I get back to the list from ask here", "asking-from-home"},
		{"why can't I click a row while asking", "asking-from-home"},
		{"what happened in this conversation while I was away", "home"},
		{"where are the files this conversation produced", "home"},
		{"where did we leave off in this conversation", "home"},
		{"what branch is this home conversation on", "home"},
		{"what does y do on a home card", "home"},
		{"what is next up on this home card", "home"},
		{"what has this home conversation spent", "home"},
		// The thirteenth wave: home's left column in two tiers, and the work band
		// on the right. All three are asked by somebody LOOKING at the screen and
		// finding something missing — most of their projects, the rows behind a
		// `▸`, and the rest of the tasks behind a fold line.
		{"why are most projects collapsed on home", "home"},
		{"how do I open a collapsed project", "home"},
		{"how do I see more tasks on the right", "home"},
		{"why did the end of a narrow home card move to another line", "home"},
		{"why doesn't hovering change the right side", "home"},
		// The fourteenth wave, both written from one person's own transcripts.
		// A reminder made from `ask here` fired into the exchange behind home's
		// pane and they were never told, sitting two panes away in an ordinary
		// chat; and every "remind me in 2 mins" opened with a `bash date …` row
		// they could see and asked about. An automation's run now draws its line
		// in the conversation that made it and raises a desktop notification,
		// and the `automation` tool ends every answer with the time.
		{"where does my reminder show up when it fires", "automations"},
		{"why did it run date before setting the reminder", "automations"},
		// The wave that made an exchange a row that outlives the screen it was
		// asked on. All three are the person's own words after using `ask here`:
		// the card was answered for them because looking at another chat closed
		// the errand, the pane drew one dim `…` for a whole turn, and nothing
		// said whether a second errand was allowed at all.
		{"why did my reminder card disappear when I opened another chat", "asking-from-home"},
		{"how do I know ask here is doing something", "asking-from-home"},
		{"why is the answer from home showing asterisks and hashes", "asking-from-home"},
		{"does the ask here pane format the answer", "asking-from-home"},
		{"can I ask two things from home at once", "asking-from-home"},
		// The wave that made home's hints name only keys that do what they say.
		// The pages said `alt+enter` was ask here's second chord, the row's foot
		// said `enter or tab` when `tab` was the next place, and a narrow pane
		// dropped the way back to the list first.
		{"is there a shortcut for ask here", "asking-from-home"},
		{"does alt+enter ask here", "asking-from-home"},
		{"why does tab leave home from an ask here row", "keys"},
		{"how do I leave the ask here pane on a narrow window", "asking-from-home"},
		// And the box under the pane, which wore home's own sentence, and on a
		// phone-width window was not drawn at all while it had the keyboard.
		{"why does the ask here box say type a follow-up", "asking-from-home"},
		{"I typed in ask here on my phone and nothing showed up", "asking-from-home"},
		{"ask here on a phone", "asking-from-home"},
		// A call inside an `ask here` errand that needed the person's ok had
		// nowhere to be answered: the row said `working` for as long as the
		// window was open. These are what somebody types looking at that row,
		// and at the question the pane now draws instead.
		{"ask here is stuck on working", "asking-from-home"},
		{"a command in ask here needs my permission", "asking-from-home"},
		{"how do I approve a command in the ask here pane", "asking-from-home"},
		// The pane's card owned its digits while a correction was being typed, so
		// "make it 10" set the reminder up at the `1`; and it took a key pressed
		// the instant it appeared. What somebody asks after either.
		{"I typed a new time and it set up the reminder anyway", "asking-from-home"},
		{"why didn't my key answer the card in ask here", "asking-from-home"},
		{"why did it set my reminder for a time that already passed", "automations"},
		{"why is there no once on my reminder card", "automations"},
		// The e2e suite found the firing that reached a conversation and was
		// never drawn in it. The page now says what is drawn and when, and this
		// is the sentence a person types when it looks like nothing happened.
		{"a reminder fired but nothing showed up in my chat", "automations"},
		// The wave that gave a standing card an outright no on the two surfaces
		// that have no `esc` to spare. Both of these are what a person types
		// when a card is up and they do not want the thing.
		{"how do I say no to a reminder from home", "home"},
		{"how do I decline a standing card", "automations"},
		// The wave that moved the standing card's answers onto the question
		// block. `esc` on that card used to be the outright no and is *later*
		// now, and the change chip became a key — both are what a person types
		// when the hand they learned stops doing what it did. The automation
		// card kept both: `esc` is later, and `o Change…` is the correction.
		{"I pressed esc on a reminder card and it did not say no", "automations"},
		{"where did 2 change when or where go on the standing card", "automations"},
		{"how do I change the time on a standing card", "automations"},
		// The wave that gave `automation` its `change` op. Before it the chat
		// could only propose a second automation beside the first, and the page
		// said so; these are the sentences a person says to the one they have.
		{"move my reminder to 5pm", "automations"},
		{"can you reschedule my water reminder", "automations"},
		{"why is my old reminder still there after I asked you to change it", "automations"},
		// The wave that gave the engine on the far machine its own ambient
		// side. This is what a person asks before they rely on it — and what an
		// attached window keeps running there now is that machine's automations.
		{"do reminders work over --host", "running-on-another-machine"},
		{"where does a reminder I set up over --host actually run", "running-on-another-machine"},
		// The wave that made home able to answer about money and about the
		// ambient side being idle. The first is asked by somebody looking at a
		// card and wanting the whole bill, not the tasks' half of it; the second
		// by somebody who typed /status because they suspect nothing is
		// happening; the third by somebody deciding whether a watch earns its
		// keep.
		{"how much has this conversation cost on home", "home"},
		{"is the ambient side off", "home"},
		{"how many times did my watch run this week", "automations"},
		// `●` used to mean only "firing", and only inside the one window doing
		// it. An automation's mark is read off the store every window reads, so
		// a person can meet a running one without having started anything
		// themselves.
		{"why does my watch show a filled dot right now", "automations"},
		// The wave that gave home a phone shape. Three sentences a person types
		// with the terminal in one hand: what this screen even is at that width,
		// how to answer another window's question from it, and how to reach a
		// task without a keyboard.
		{"how do I use home on my phone", "home"},
		{"how do I approve a command from my phone", "home"},
		{"how do I open a task by tapping", "tasks"},
		// The background checks that were on out of the box are gone — nothing is
		// installed on the machine, and an automation runs only while a window is
		// open — and the two sentences a person says about that are still the
		// plain question and the plain wish.
		{"does it run when my terminal is closed", "automations"},
		// And the same question asked as a fear rather than as a feature: the
		// conversation itself goes on in its engine when the window closes.
		{"if I close this window does the chat stop", "home"},
		{"turn off background checks", "automations"},
		{"i have two copies of codeaf, which one runs the background checks", "automations"},
		{"two copies of codeaf and my reminders fired twice", "automations"},
		{"does CODEAF_HOME move the background timer", "automations"},
		// App-closed watch with no window and no helper, a key that is missing or
		// disconnected, the one-shot that must not toast, and a pass the machine
		// slept through. Each is the question a person asks about an
		// automation's real limits.
		{"does a watch keep running with the app closed, is there a helper", "automations"},
		{"my key is missing or disconnected will my reminder retry", "automations"},
		{"will a once watch pop a desktop notification or toast", "automations"},
		{"what happens to a check missed while my computer was off", "automations"},
		// The wave that gave the ambient side a reach: an order that governs one
		// chat, one project, or everything. Each of these is what somebody types
		// looking at the page, at the card's `where` band, or at the one line a
		// conversation opens with.
		// A RULE IS A MEMORY MARKED ALWAYS NOW (what-i-remember.md's `Always`
		// sections), so the questions about
		// making one, which rules hold here and how far one reaches are answered
		// on the memory page. What stood on a clock is an automation, and the
		// standing page's own words — the page, the count, the line a
		// conversation opened with — are answered where automations.md says what
		// became of them.
		{"what rules do you have here", "what-i-remember"},
		{"how do I make it always do something", "what-i-remember"},
		{"do you have automations", "automations"},
		{"what does the standing orders page show", "automations"},
		{"does this rule apply to all my projects", "what-i-remember"},
		{"not in this project", "what-i-remember"},
		{"why does it say 3 standing orders here", "automations"},
		{"when does a standing order go off on home", "home"},
		// The wave that gave a rule with no trigger a shape of its own. These are
		// the words somebody uses for one before they have heard the word
		// "standing" at all — a style rule, a convention, a preference — plus the
		// two questions the shape provokes: how do I set one, and how does it know
		// I meant always rather than just now.
		{"always do it this way", "what-i-remember"},
		{"can you remember my coding style rule", "what-i-remember"},
		{"how do I set a standing order", "automations"},
		{"how does it know I mean always", "what-i-remember"},
		{"is that an instruction or a rule", "what-i-remember"},
		{"our conventions for this repo", "what-i-remember"},
		// And the rule in the words of somebody about to make one, and the
		// command that makes it.
		{"how do I make it always use tabs", "what-i-remember"},
		{"make a rule for this repo", "what-i-remember"},
		{"/always", "what-i-remember"},
		{"how do I switch a rule off without forgetting it", "what-i-remember"},
		{"how many rules ride along in every conversation", "what-i-remember"},
		// The deliberate gesture and the visible door, in the words of somebody
		// reaching for them — or noticing that recognition missed. The exact
		// door for something on a clock is `/automations add` now, and for a
		// rule `/always`.
		{"how do I force it to be standing", "automations"},
		// The words somebody types for getting rid of one. An automation has a
		// real delete — `d`, twice — and the page has to be reachable in the old
		// words as well as the new.
		{"delete a standing order", "automations"},
		{"get rid of a standing order", "automations"},
		{"how do I make this permanent", "what-i-remember"},
		{"it didn't notice this was a rule and did it once", "what-i-remember"},
		{"can I click keeping an eye on 2", "automations"},
		// THE AUTOMATIONS WAVE (automations.md):
		// a reminder, scheduled work or a watch, on a clock, only while a codeaf
		// window is open. Asked the ways people meet them — saying one, typing
		// one exactly, finding the list, a card in front of them, a line or a
		// banner they did not expect, what one costs, and what they cannot do.
		{"what is an automation", "automations"},
		{"what is the difference between a reminder and a watch", "automations"},
		{"remind me in 20 minutes", "automations"},
		{"every weekday at 8:30 run the tests", "automations"},
		{"can you check something every 15 minutes", "automations"},
		{"tell me when a new invoice arrives in my mail", "automations"},
		{"how do I list my automations", "automations"},
		{"how do I turn off a reminder", "automations"},
		{"how do I resume a paused automation", "automations"},
		{"how do I run an automation now", "automations"},
		{"how do I stop a run that is going", "automations"},
		{"how do I edit a reminder", "automations"},
		{"how do I change the time of a reminder", "automations"},
		{"what does d again deletes it mean", "automations"},
		{"what does open where it was asked do", "automations"},
		{"why did I get this reminder", "automations"},
		{"what did my automation do last week", "automations"},
		{"what does couldn't check mean", "automations"},
		{"what does ran out of its 30m mean", "automations"},
		{"what does codeaf closed before it finished mean", "automations"},
		{"what does nothing new mean", "automations"},
		{"what does late mean on an automation", "automations"},
		{"will my reminder fire if codeaf is closed", "automations"},
		{"will my reminder run if my laptop is asleep", "automations"},
		{"can I quit while an automation is running", "automations"},
		{"why did quitting say an automation is running", "automations"},
		{"do I get a desktop notification when a reminder goes off", "automations"},
		{"why no notification for my reminder", "automations"},
		{"does a reminder cost anything", "automations"},
		{"how much can one automation run spend", "automations"},
		{"can I give an automation more time", "automations"},
		{"how do I write a cron schedule", "automations"},
		{"what time zone does a schedule use", "automations"},
		{"can I schedule something on the first of the month", "automations"},
		{"what does the automation card show", "automations"},
		{"what does o Change do on the card", "automations"},
		{"what does save and run it now do", "automations"},
		{"what is save this automation", "automations"},
		{"what does /automations add do", "automations"},
		{"how do I type an automation exactly", "automations"},
		{"how do I find an automation's id", "automations"},
		{"is there a phone notification for automations", "automations"},
		{"can a watch trigger on a webhook", "automations"},
		{"will an automation run twice", "automations"},
		{"can an automation set up another automation", "automations"},
		{"can a task set up a reminder", "automations"},
		{"does scheduled work run in a worktree", "automations"},
		{"keep the work on a branch for review", "automations"},
		{"what is codeaf clock", "automations"},
		{"what is CODEAF_NO_AUTOMATIONS", "automations"},
		{"what is the automation_report tool", "automations"},
		{"where is the automations database", "automations"},
		{"where did standing orders go", "automations"},
		{"what happened to /standing", "automations"},
		{"is my old standing order still there", "automations"},
		{"do automations work over ssh", "running-on-another-machine"},
		// The wave that gave home's landed rows an aim. Somebody looking at a
		// `needs you` row that has sat for four days asks two things — what does
		// pressing it actually show me, and how do I make it go away — and both
		// used to be asked in front of a door that opened a conversation with no
		// trace of the task the row was named after.
		{"I clicked the needs you row and it just opened the chat", "home"},
		{"what opens when I press a landed row on home", "home"},
		{"the needs you row has been there for days", "home"},
		{"how do I clear a needs your look row", "home"},
		// The wave that fixed where the cursor wakes on a wide home, and gave a
		// zone with nothing under it something to say. Both are asked by somebody
		// looking at the screen: the arrow went somewhere they did not expect, and
		// a dim word is sitting over what looks like nothing.
		{"why does the cursor start in the middle of home", "home"},
		{"where does the first down arrow go on home", "home"},
		{"what is that line under needs you", "home"},
		{"what goes in the moving column", "home"},
		// The wave that gave the section holding the cursor a marked heading.
		// Somebody sees one heading darker than the rest and asks what it means;
		// somebody else has the opposite problem and cannot tell which of three
		// columns their arrow keys are in. Both land on the same two sections.
		{"why is the needs you heading highlighted", "home"},
		{"how do I know which column I am in", "home"},
		{"why is one project name darker than the others", "home"},
		{"which section is my cursor in on home", "home"},
		// The mission-control wave (#783) made home seven panels. These are the
		// questions somebody asks standing in front of it: what is running, what
		// today cost, what happened while they were away, how to start somewhere
		// else, why a panel is only a dim line, and where the arrows and the old
		// card went — and the two things home says it cannot do yet.
		{"what is running on this machine right now", "home"},
		{"what is running right now", "home"},
		{"how much did today cost", "home"},
		{"what did it do while I was away", "home"},
		{"what is the since you left panel", "home"},
		{"start a chat in another folder", "home"},
		{"why is the home screen empty", "home"},
		{"what does the dim line under a panel heading mean", "home"},
		{"how do I move between the columns on home", "home"},
		// The arrows stopped crossing columns on 2026-09-17, and four pages went
		// on saying they did; `→` opens the row's verbs and nothing crosses.
		{"can I walk to the projects column with the arrow keys", "home"},
		{"do the arrow keys cross columns on home", "places"},
		{"what does the right arrow do on home", "places"},
		// And ctrl+e, which the keys page said closed a tab after #1750 made it
		// the delete confirmation.
		{"what does ctrl+e do on home", "keys"},
		{"why is the cursor on my previous chat when I open home", "home"},
		{"why did home cut off panels on a small terminal", "home"},
		{"what does 3 more mean on home", "home"},
		{"how do I expand a panel on home to see the rest", "home"},
		{"where did the card on home go", "home"},
		{"where did standing and memory go from the tab bar", "home"},
		// /help said the numbers came "in the tab bar's own order", and memory is
		// the fifth word on the bar and `alt+8`.
		{"why is memory alt+8 when it is fifth on the tab bar", "home"},
		{"do the alt numbers follow the tab bar", "home"},
		{"can I stop another window task from home", "home"},
		{"is there a something is wrong panel", "home"},
		// The wave that stopped guessing at the terminal's background and asked
		// it. Three of these are somebody checking whether the surface knows what
		// it is sitting on — the first two before switching to a light terminal,
		// the third from a terminal that never answers and gets the built-in
		// palette. The fourth is the defect the measurement fixes, in the words
		// of the person looking at it.
		{"does it detect my terminal theme", "screen"},
		{"can it use my terminal's light background", "screen"},
		{"why are the colors the same on every terminal", "screen"},
		{"the text is too bright on my black terminal", "screen"},

		// The earned hints. Asked the four ways somebody meets them: seeing a
		// sentence in the border and not knowing what it is, noticing it has
		// gone, wanting it gone, and wondering what a line about a new build was.
		{"what was that tip above the message box", "hints-and-tips"},
		{"why did the hint disappear", "hints-and-tips"},
		{"how do I turn off hints", "hints-and-tips"},
		{"stop showing tips", "hints-and-tips"},
		{"what is a news line", "hints-and-tips"},
		{"what is the dim sentence above the rule on home", "hints-and-tips"},
		{"does the @ file list work on home", "home"},
		{"is there an /image command", "attaching-files"},
		{"the tip on home changed by itself", "hints-and-tips"},
		{"every hint codeaf can show", "hints-and-tips"},
		{"is a retired tip gone for good", "hints-and-tips"},
		{"a tip appeared in my conversation after a while", "hints-and-tips"},
		{"why does the hint only show up when I stop typing", "hints-and-tips"},
		// Hints count as shown after enough time on screen; exhausted hints leave no row.
		{"how long does a tip have to be on screen to count", "hints-and-tips"},
		{"no hints at all any more, home's row is blank", "hints-and-tips"},
		{"can I search my conversations with memory off", "places"},
		{"search says what was said is not indexed", "places"},

		// The wave that made the places follow the session's machine. These are
		// the user’s own sentences, from the report that started it: they
		// attached over --host, pressed space-space, got one dim line, and said
		// "i thought we can open multiple terminals and things would just auto
		// transfer and work". Every one of these has to land somewhere that
		// answers rather than somewhere that used to.
		{"i pressed space space over --host and got one line", "places"},
		{"why is home empty when I connect to another machine", "places"},
		{"can I search old chats on the machine I connected to", "places"},
		{"can I put away a conversation on the other machine", "places"},
		{"whose projects am I looking at over --host", "places"},
		{"does the tasks page show the other machine's work", "places"},
		{"the tasks tab showed work that is not on this machine", "places"},
		{"what does on tower at the end of the tab bar mean", "places"},
		{"which places work over --host", "places"},
		{"why does spend say this session is on another machine", "places"},
		{"can I search my old chats over --host", "places"},
		{"does memory work when I connect to another machine", "places"},
		{"why is nothing marked folder gone on a remote home", "places"},
		{"do the tab numbers get mixed up between two machines", "places"},
		{"can I open multiple terminals and have things just transfer", "running-on-another-machine"},
		{"how do I work on the same conversation from two computers", "running-on-another-machine"},
		{"what is the difference between another window and another machine", "running-on-another-machine"},
		{"does home work over --host", "running-on-another-machine"},
		{"can I change the Teams settings on another machine", "running-on-another-machine"},
		{"where do team defaults go over a connection", "running-on-another-machine"},
		{"can I edit team defaults over --host", "commands"},

		// The wave that stopped a rebuild on the far machine from trapping
		// somebody. These are the words a person actually uses at the moment it
		// happens: they updated codeaf over there, `codeaf version` agreed, and
		// the connection still told them to update the older half.
		{"I updated codeaf on that machine and it still says the versions differ", "running-on-another-machine"},
		{"I rebuilt codeaf on my dev box and --host still refuses", "running-on-another-machine"},
		{"it says the two halves have to be the same build but they are", "running-on-another-machine"},
		{"it says tower is still running an older codeaf", "running-on-another-machine"},
		{"how do I stop the thing holding my session on that machine", "staying-on-that-machine"},
		{"what does codeaf engine --stop do", "staying-on-that-machine"},
		{"does the session host notice when I rebuild codeaf", "staying-on-that-machine"},

		// The wave that made the files on the far machine things this one can
		// open. These are the sentences somebody types with a hosted session in
		// front of them: the click, the download, the drag, the picture they
		// cannot see, and the two questions the copies provoke.
		{"how do I open a file that is on the other machine", "opening-files-from-that-machine"},
		{"why is that path not clickable over --host", "opening-files-from-that-machine"},
		{"can I tab complete a path for /attach", "attaching-files"},
		{"where does an attached file go over --host", "attaching-files"},
		{"I dropped a file and nothing happened", "attaching-files"},
		// The wave that made a KEYSTROKE-shaped drop land. the conversation met both of
		// these on a real terminal over --host, and both are asked in the words
		// they used: the refusal they were given, and what they were looking at
		// when they gave up on it.
		{"I dropped a file and it said unknown command", "attaching-files"},
		{"drag and drop shows the path as text", "attaching-files"},
		{"why is the path of my screenshot in the message box", "attaching-files"},
		{"my screenshot path has spaces and stays text", "attaching-files"},
		{"my terminal types the drop instead of pasting it", "attaching-files"},
		{"I dragged a screenshot from Windows and it pasted c:/Users as text", "attaching-files"},
		{"does drag and drop work on WSL", "attaching-files"},
		{"can I paste an image from the clipboard", "attaching-files"},
		{"can I drop a file after a slash command", "attaching-files"},
		{"can I attach a whole folder", "attaching-files"},
		{"how do I mention a file, a team or another chat with @", "attaching-files"},
		{"how do I download a file from my dev box", "opening-files-from-that-machine"},
		{"can I drag a file onto the browse page to upload it", "opening-files-from-that-machine"},
		{"where do the files I fetched from the other machine go", "opening-files-from-that-machine"},
		{"if I edit the copy does it change the file over there", "opening-files-from-that-machine"},
		{"how do I see the picture it made on the far machine", "opening-files-from-that-machine"},
		{"cmd click does not open the file on the server", "opening-files-from-that-machine"},
		{"where did my picture go over ssh", "making-pictures-audio-and-video"},
		{"how do I browse the folders on the other machine", "opening-files-from-that-machine"},
		{"can anyone else open these 127.0.0.1 links", "opening-files-from-that-machine"},
		{"how big a file can I bring back over a connection", "opening-files-from-that-machine"},

		// The wave written from a screenshot of a crowded column: thirteen
		// landed jobs three lines each, `standing` squeezed to one cut-off row,
		// and a wheel over the whole thing scrolling the conversation. A person
		// meets this with a mouse in their hand and says "sidebar", "scroll" and
		// "where did the details go", so those are the words.
		{"why won't the sidebar scroll with my mouse", "screen"},
		{"how do I scroll the task column", "screen"},
		{"where did my finished task's details go on the column", "screen"},
		{"how do I see the log path of a job that already finished", "screen"},
		{"why does the right column only show three standing orders", "screen"},

		// THE FOLDED INSTRUCTION, asked the four ways people meet it: complaining
		// about the space it used to take, seeing the fold line and not knowing
		// what it is, wanting the rest of it, and wanting it small again.
		{"the task description takes up the whole page", "tasks"},
		{"what does 14 more lines mean at the top of a task", "tasks"},
		{"how do I see the full task description", "tasks"},
		{"how do I collapse the long brief in a task", "tasks"},

		// THE PLACES, asked the way somebody meets them: seeing a row of words
		// under the top line and not knowing what it is, wanting a key for one,
		// finding a page that says what it is for and nothing else, and hitting
		// the one state where a letter is not a letter.
		{"what is the row of words at the top of the screen", "places"},
		{"how do I get to the tasks page without a command", "places"},
		{"is there a keyboard shortcut to jump between pages", "places"},
		{"what does the number beside a tab mean", "places"},
		{"why does the spend page only have three sentences on it", "places"},
		{"how do I see all the keyboard shortcuts", "places"},
		{"what does the right arrow do on a row", "places"},
		{"where do I type on the standing page", "places"},
		{"what is the here ~/ thing next to the box", "places"},
		{"how do I start a task from any page", "places"},
		{"what are the three lines that appear when I press alt+enter", "places"},
		{"how do I change which project a task runs in before I send it", "places"},
		{"what does alt+w do", "places"},
		// THE PLATFORM QUESTION, in the four shapes it actually arrives in: the Mac
		// user whose option key is composing accents (which is what they SEE, so
		// they ask about the character rather than about the modifier), the person
		// wondering whether the manual's `alt+` is their `opt+`, the one who tried
		// `ctrl+1` because the number is drawn on the tab, and the Windows user
		// checking whether any of it applies to them.
		{"why does option type ¡ instead of jumping to a place", "screen"},
		{"use option as meta", "screen"},
		{"is alt the same as option on a mac", "screen"},
		{"does ctrl+1 go to a place", "keys"},

		// the user’s OWN WORDS, on the day the jumps were dead everywhere but
		// the message box: "option left right and cmd and clicking does not seem
		// to work". A person reports the KEY they pressed, never the name the
		// terminal sent it under, so the page has to answer `option+←` and
		// `cmd+←` and not only `alt+b` and `ctrl+a`.
		{"option left right and cmd does not seem to work", "keys"},
		{"option left doesn't work", "keys"},
		{"option arrow does not jump a word", "keys"},
		{"cmd left does nothing", "keys"},
		{"how do I jump a word on a mac", "keys"},
		{"jump to the start of the line", "keys"},
		{"why does ctrl+left do nothing on a mac", "keys"},
		{"word jump does not work in the home box", "keys"},
		{"clicking the box does not move the cursor", "keys"},
		{"cmd right archived my conversation", "keys"},
		{"natural text editing iterm2", "keys"},
		{"do the alt chords work on windows", "screen"},
		{"how do I pick the model a task runs on before starting it", "places"},
		{"why did pressing alt+enter not send my task straight away", "places"},
		{"how much money can a task spend before it stops and asks me", "tasks"},
		{"how do I set a spend limit on a task before I send it", "tasks"},
		// The hosted rail, met the way it was actually reported: work that ran on
		// the far machine with nothing on the column beside the conversation.
		{"I started a task over ssh and the sidebar stayed empty", "tasks"},
		{"my task ran on the remote machine but there is no row for it", "tasks"},
		{"task started over host does not show on the roster", "tasks"},
		{"the task page does not list the task I just started", "tasks"},
		{"a run's transcript could not be read on that machine", "adaptive-runs"},

		// The wave that gave the room one keyboard. Two windows on one hosted
		// conversation used to race each other in silence; now the newest one
		// types and the rest watch. These are the sentences somebody types with a
		// composer that has just turned into a line they did not ask for — and
		// the ones they type at the OTHER window, wondering what it did.
		{"someone else is typing", "staying-on-that-machine"},
		{"why can't I type", "staying-on-that-machine"},
		{"two terminals on the same chat", "staying-on-that-machine"},
		{"what does --no-host do", "staying-on-that-machine"},
		{"take over the keyboard", "staying-on-that-machine"},
		{"my input box turned into one line", "staying-on-that-machine"},
		{"what does typing from now mean", "staying-on-that-machine"},
		{"can two windows share one conversation", "staying-on-that-machine"},
		{"how do I get the keyboard back", "staying-on-that-machine"},
		{"is my draft lost when the other window takes over", "staying-on-that-machine"},
		{"does the other window see the turn I started", "staying-on-that-machine"},
		{"what happens to the keyboard when a window closes", "staying-on-that-machine"},
		{"my window came back and now I cannot type", "when-the-connection-drops"},
		{"it said a reading fell over once", "when-the-connection-drops"},
		{"my task column went empty after it reconnected", "when-the-connection-drops"},
		{"does the roster come back after a reconnect", "when-the-connection-drops"},
		{"it says the keyboard is on another machine", "staying-on-that-machine"},

		// THE MANUAL'S OWN DOOR. Until it had one the manual had exactly one
		// reader and it was not the person: every lookup was a model call, so it
		// wanted a key and cost money, and what came back was a retelling. These
		// are the words somebody uses when they want to read it themselves —
		// from the conversation, and from a terminal where nothing is set up yet.
		// LANES — the machine behind the model id. The page had no probe of its
		// own until now, which meant every question about the endpoint that
		// answered was reaching whichever page happened to repeat the word.
		// One per heading, in the words somebody says in front of it.
		//
		// The floating alias, asked the three ways it is met: the word on the
		// end of the shipped model's name, the record naming a build the person
		// never picked, and the character in front of it that looks like a path.
		{"what does latest mean in the model name", "lanes"},
		{"why does via say 0731 when I picked latest", "lanes"},
		{"the model name has a tilde in it", "lanes"},
		{"why are some model names prefixed with a squiggle", "lanes"},
		// AND ENTER ON THE CONTAINER ROW, asked by somebody who pressed it and
		// watched a list appear where they expected the menu to close.
		{"why did pressing enter on openrouter open a list", "lanes"},
		{"what does enter on the openrouter row do", "lanes"},
		{"why does this model start with ~", "lanes"},
		// AUTO, asked from a terminal rather than from a conversation. The
		// first two are somebody deciding whether the headless doors get any of
		// this at all, and the third is the one people ask on day one, before
		// codeaf has timed anything of theirs.
		{"does codeaf do pick the fastest endpoint too", "lanes"},
		{"does a headless run choose between lanes", "lanes"},
		{"why did it pick that host on my very first message", "lanes"},
		{"why did my first message go to the most expensive provider", "lanes"},
		// Naming the machine yourself — asked as the worry underneath it, which
		// is whether a pin is honoured — and reading the line that says which
		// machine actually answered.
		{"will it send my work to a different lane than the one I pinned", "lanes"},
		{"does codeaf do use the lane I pinned", "lanes"},
		{"is my pinned host used when I run from a terminal", "lanes"},
		// And the one thing that ends a pin without the person: the router
		// saying that machine cannot serve that model at all (issue #456). It
		// is asked as somebody reads it on the screen and wants to know what it
		// costs them.
		{"I pinned a provider and it says it cannot serve this model, what happens now", "lanes"},
		// And the base that will not carry the pin at all, which is the #433
		// question in the words somebody on a proxy actually types.
		{"I pinned a lane but I am on a proxy, does the pin still work", "lanes"},
		{"what does via cloudflare mean on the status line", "lanes"},
		// The offer, from the side the page owns: what the answer NO would be.
		// The key itself is the keys page's, because that is where somebody
		// looking for a keystroke looks.
		{"how do I say no to switch to auto", "lanes"},
		{"what key answers switch to auto", "keys"},
		// The wait nothing can end, and the row that turns it off.
		{"what does all lanes slow still waiting mean", "lanes"},
		{"how do I turn off endpoint routing", "lanes"},
		// The picker's lanes, asked by somebody who pressed the arrows and saw
		// nothing move, and by somebody reading `@cloudflare` on the name
		//.
		{"how do I change the host for a model", "lanes"},
		{"which host am I pinned to", "lanes"},
		{"left and right arrows in the model picker do nothing", "lanes"},
		{"what does the @ after the model name mean", "lanes"},
		{"the model picker says no machine has been measured for this model yet", "lanes"},
		{"how do I read the manual", "commands"},
		{"is there a help page", "commands"},
		{"show me the page about a command", "commands"},
		{"can I read the manual from the terminal", "commands"},
		{"does reading the manual cost anything", "commands"},
		{"list every page of the manual", "commands"},
		// /manual is a question put to the model since 2026-09-22, asked by
		// somebody who typed it on home and watched a conversation open, and by
		// somebody who remembers it printing the page.
		{"why did /manual open a conversation", "commands"},
		{"does /manual ask the model or just print the page", "commands"},
		// The wave that gave /status a second form. Each of these is asked by
		// somebody who wants the session's facts for a PROGRAM rather than for
		// their own eyes — the plain wish, the flag met in the command list, and
		// the reason they want it — and the page they must reach is the one that
		// says what the object carries and what it leaves out.
		{"can I get the status as json", "commands"},
		{"what does /status --json print", "commands"},
		{"print the status line facts as json for a script", "commands"},
		{"is there a machine-readable status", "commands"},

		// PAIRING, ASKED BY SOMEBODY WHO WATCHED IT CONTRADICT ITSELF. The machine
		// used to say "paired" before it had written the device into its list, so a
		// first `--at` on a slow disk could be told in the next breath that the
		// device had been stopped. It cannot any more, and the words a person brings
		// to that are the two sentences they just read on their own screen.
		{"it said paired and then that the device was stopped, what happened?", "reaching-this-machine-without-ssh"},
		// PAIRING ANOTHER COMPUTER, ASKED IN THE WORDS OF SOMEBODY WITH A NEW LAPTOP.
		// The code, the three words and the one attempt are one page; the verbs
		// (`/pair`, `codeaf pair`, `/sync`, `/link`, `/laptop`) are how a person
		// finds it, and none of these asks for the remote-access door.
		{"how do I use this on my laptop", "use-this-on-another-computer"},
		{"connect another computer", "use-this-on-another-computer"},
		{"sync my chats", "use-this-on-another-computer"},
		{"pair", "use-this-on-another-computer"},
		{"get my chats on my other computer", "use-this-on-another-computer"},
		{"move my chats to a new machine", "use-this-on-another-computer"},
		{"can I use codeaf on two computers", "use-this-on-another-computer"},
		{"how do I get my chats on my phone", "use-this-on-another-computer"},
		{"I got a new laptop", "use-this-on-another-computer"},
		{"log in on another machine", "use-this-on-another-computer"},
		{"share my conversation with my other computer", "use-this-on-another-computer"},
		{"what is the code for", "use-this-on-another-computer"},
		{"the code did not work", "use-this-on-another-computer"},
		{"I lost my laptop and it had my chats", "use-this-on-another-computer"},
		{"what does /pair do", "use-this-on-another-computer"},
		{"what are the three words it shows on both screens", "use-this-on-another-computer"},
		{"it asks y / n about a device, what do I answer", "use-this-on-another-computer"},
		{"someone typed a wrong code, new code", "use-this-on-another-computer"},
		{"how many tries does a pairing code get", "use-this-on-another-computer"},
		{"does the relay see my chats when I pair", "use-this-on-another-computer"},
		{"can I use my own relay to pair", "use-this-on-another-computer"},
		{"sync is off (CODEAF_SYNC_URL=off); pairing needs a sync address", "use-this-on-another-computer"},
		{"does revoking a device take my chats back", "use-this-on-another-computer"},
		// LOCKING OUT A LOST COMPUTER FOR GOOD, ASKED BY SOMEBODY WHO READ THAT
		// REVOKING IS NOT ENOUGH. The words are the wish (lock it out, make it
		// useless), the verb they will have met (rotate), and the worry (what does
		// the stolen one still have).
		{"my laptop was stolen and I want it locked out for good", "lock-out-a-lost-computer"},
		{"codeaf identity rotate", "lock-out-a-lost-computer"},
		{"how do I rotate my identity", "lock-out-a-lost-computer"},
		{"make a new identity so the stolen computer cannot read my new chats", "lock-out-a-lost-computer"},
		{"what does a stolen computer still keep after I rotate", "lock-out-a-lost-computer"},
		{"do I have to change my provider keys after a rotation", "lock-out-a-lost-computer"},
		{"it says this identity was already rotated", "lock-out-a-lost-computer"},
		{"a rotation stopped half way, what now", "lock-out-a-lost-computer"},
		{"what does /laptop do", "use-this-on-another-computer"},
		{"how do I move my identity to another machine without a relay", "use-this-on-another-computer"},
		{"no pairing is waiting under 42", "use-this-on-another-computer"},
		{"what does codeaf pair do", "use-this-on-another-computer"},
		{"what does the relay store about me", "relay-what-it-stores-and-sees"},
		{"can the relay operator read my chat titles", "relay-what-it-stores-and-sees"},
		{"what metadata can the relay see, like my IP address", "relay-what-it-stores-and-sees"},
		{"is there a hosted relay or do I run my own", "relay-hosted-or-your-own"},
		{"how do I set CODEAF_SYNC_URL", "relay-hosted-or-your-own"},
		{"codeaf relay --listen --store how do I run my own relay", "relay-hosted-or-your-own"},
		{"is there a docker image for the relay", "relay-hosted-or-your-own"},
		{"is there a storage limit on the relay", "relay-limits-and-refusals"},
		{"how much sync space am I using", "relay-limits-and-refusals"},
		{"how close am I to the relay limit", "relay-limits-and-refusals"},
		{"how big is my relay storage", "relay-limits-and-refusals"},
		{"why does my chat not sync and say nothing, is the relay full", "relay-limits-and-refusals"},
		{"what is the limit on new identities from one network", "relay-limits-and-refusals"},
		{"the chat says your sync space is full", "relay-limits-and-refusals"},
		{"my sync space is full, how do I free it?", "relay-limits-and-refusals"},
		{"does deleting a chat free sync space?", "relay-limits-and-refusals"},
		{"the relay is asking this computer to slow down", "relay-limits-and-refusals"},
		{"I lost all my computers, can I recover my chats", "losing-every-device"},
		{"is there a codeaf identity rotate", "losing-every-device"},
		{"I typed the code on the first screen and nothing happened", "use-this-on-another-computer"},
		// THE CROSS-COMPUTER FEATURES, ASKED IN A PERSON'S OWN WORDS: quiet first
		// launch, the link and its token, the devices list, taking a chat back, what a
		// move carries, and memory across computers.
		{"is my code sent anywhere before I pair", "use-this-on-another-computer"},
		{"does codeaf send anything before I pair a second computer", "use-this-on-another-computer"},
		{"what does sync is waiting until another machine is added mean", "use-this-on-another-computer"},
		{"what is the https codeaf.agentfield.ai/p link", "add-or-remove-a-computer"},
		{"what is the bare token for pairing a headless server", "add-or-remove-a-computer"},
		{"how do I pair a server with no browser", "add-or-remove-a-computer"},
		{"how do I approve a new computer from a terminal", "add-or-remove-a-computer"},
		{"why does it say running on build-box offline", "home"},
		{"what does the offline holder mean when I try to continue a chat", "continuing-a-chat-on-another-computer"},
		{"what does leave it there do", "continuing-a-chat-on-another-computer"},
		{"when was a device last seen", "add-or-remove-a-computer"},
		{"what does the removed computer see after I remove it", "add-or-remove-a-computer"},
		{"can I remove a device from settings", "add-or-remove-a-computer"},
		{"where are my computers in the settings page", "add-or-remove-a-computer"},
		{"how do I revoke a computer in settings", "add-or-remove-a-computer"},
		{"add another device from settings", "add-or-remove-a-computer"},
		{"what happens to node_modules when I move a chat", "home"},
		{"are my job logs moved with the chat", "home"},
		{"does the task history come with the chat to another computer", "home"},
		{"do kept branches come along when I move a chat", "home"},
		{"does my spend move with a chat to another computer", "home"},
		{"do my usage numbers sync between computers", "home"},
		{"two files with the same name in different case after a move", "home"},
		{"a folder was left out of the move because it could not be read", "home"},
		{"how do I take a chat back from my other computer", "continuing-a-chat-on-another-computer"},
		{"what happens if two computers continue the same chat at once", "continuing-a-chat-on-another-computer"},
		{"which computer coordinates cluster status cluster lead", "continuing-a-chat-on-another-computer"},
		{"how does a delegated worker claim an assignment or run parallel tasks", "continuing-a-chat-on-another-computer"},
		{"will an interrupted worker replay tools after a crash or reassignment", "continuing-a-chat-on-another-computer"},
		{"can a worker access all my chats or approve pairing", "continuing-a-chat-on-another-computer"},
		{"worker restarts draining and learner metadata visibility", "continuing-a-chat-on-another-computer"},
		{"why does it say this chat is arriving", "continuing-a-chat-on-another-computer"},
		{"does /remember work on my other computer", "what-i-remember"},
		{"are my memories shared across computers", "what-i-remember"},
		{"too many pairing attempts from this network", "relay-limits-and-refusals"},
		{"this computer was revoked what does it say", "add-or-remove-a-computer"},
		{"how do I use my own relay instead of the hosted one", "relay-hosted-or-your-own"},
		{"where does sync go by default", "relay-hosted-or-your-own"},
		{"the pairing link says it ran out before anyone approved it", "add-or-remove-a-computer"},
		{"the link says that request was already answered", "add-or-remove-a-computer"},
		{"it says the check number does not fit that device", "add-or-remove-a-computer"},
		{"how many pairing links can I make in an hour", "add-or-remove-a-computer"},
		{"why is my memory missing on the new laptop", "what-i-remember"},
		// THE TERMINAL VERBS. Six of them — `why`, `notebook`, `competence`,
		// `services`, `wake` and `rebuild` — were in no page at all, so a person
		// who asked the chat how to see what a piece of work did was answered by
		// improvisation. These are the words a developer actually types, and the
		// gate that would have caught the omission is
		// TestTheChatManualMentionsEveryVerbTheCommandLineAnswersTo.
		{"can I run this without the chat", "running-from-the-terminal"},
		{desktopHomebrewQuestion, "running-from-the-terminal"},
		{"how do I stop an automation asking before every run", "running-from-the-terminal"},
		{"what does Go, and stop asking do on a standing order", "running-from-the-terminal"},
		{"trust my standing order when I agree to it so its first run does not ask", "running-from-the-terminal"},
		{"my hourly order has a run waiting for my go, will it ask again every hour", "running-from-the-terminal"},
		{"I trusted an order while a run was waiting for my go, what happens to that run", "running-from-the-terminal"},
		{"how do I list my chats on every machine from the terminal", "running-from-the-terminal"},
		{"codeaf cell list --all", "running-from-the-terminal"},
		{"a chat is running on my other computer how does home show it", "home"},
		{"what does tower offline mean on a chat row", "home"},
		{"home says other machines unreachable", "home"},
		{"how do I turn on sync between my machines", "running-from-the-terminal"},
		{"what is CODEAF_SYNC_URL", "running-from-the-terminal"},
		{"how often does sync send my turns CODEAF_SYNC_INTERVAL_MS", "running-from-the-terminal"},
		{"cell list says sync is off", "running-from-the-terminal"},
		{"where are my chats stored", "use-this-on-another-computer"},
		{"how do I turn off sync", "use-this-on-another-computer"},
		{"how do I self-host the relay", "use-this-on-another-computer"},
		{"is my code private when my chats sync", "use-this-on-another-computer"},
		{"which relay do my chats sync through by default", "use-this-on-another-computer"},
		{"how do I continue a chat here that my other computer left", "home"},
		{"what does last durable turn ago up to turns may still be on tower mean", "home"},
		{"my unsaved edits here were kept as turns", "home"},
		{"how do I discard the turns from a branch row", "home"},
		{"can I merge a branch from another machine", "home"},
		{"how do I update codeaf to the latest version", "running-from-the-terminal"},
		{"how do I install the latest dev build beside my codeaf", "running-from-the-terminal"},
		{"what is devaf", "running-from-the-terminal"},
		{"devaf", "running-from-the-terminal"},
		{"what is stageaf", "running-from-the-terminal"},
		{"stageaf", "running-from-the-terminal"},
		{"how do I install the staging build", "running-from-the-terminal"},
		{"how often does staging update", "running-from-the-terminal"},
		{"can I run two versions of codeaf side by side", "running-from-the-terminal"},
		{"how do I keep my dev build up to date", "running-from-the-terminal"},
		{"install codeaf with a different file name", "running-from-the-terminal"},
		// C13: These are the words a person brings to the update section.
		{"is there a newer version", "running-from-the-terminal"},
		{"how do I update codeaf", "running-from-the-terminal"},
		{"update codeaf", "running-from-the-terminal"},
		{"it says a new version is out every time I start", "running-from-the-terminal"},
		// The launch that installs a release and starts on it before the chat
		// opens, in the words of somebody who just watched it happen — and of
		// somebody who wants it to stop, or to stay on the version they have.
		{"does codeaf update itself automatically", "running-from-the-terminal"},
		{"why did codeaf restart on a new version when I opened it", "running-from-the-terminal"},
		{"how do I stop codeaf from updating itself", "running-from-the-terminal"},
		{"pin codeaf to an older version", "running-from-the-terminal"},
		{"how do I stay on an old version of codeaf", "running-from-the-terminal"},
		{"will my devaf update itself", "running-from-the-terminal"},
		// The ending #593 added, in the words somebody meets it in: on the
		// stderr line they have just read, on the word in `--json`, and on the
		// exit code they are staring at with a perfectly good answer above it.
		// The page had none, and a page whose retrieval nothing holds is a page
		// the chat talks over the top of — see the lanes page and #453.
		{"what does it mean when a run says it was delivered without a check", "running-from-the-terminal"},
		{"what does stop unchecked mean", "running-from-the-terminal"},
		{"why did my headless run exit 2 when the answer looks fine", "running-from-the-terminal"},
		// C6: the unattended road and the session task road have different
		// checks, and the manual must answer in the words a person brings to each.
		{"what checked my unattended run", "running-from-the-terminal"},
		{"does task.audit apply to codeaf do", "running-from-the-terminal"},
		{"did anything check that headless run", "running-from-the-terminal"},
		{"what judged the delivery", "running-from-the-terminal"},
		{"what does codeaf wake do", "running-from-the-terminal"},
		// "how do I see what a task did" is deliberately NOT here: in the chat a
		// task's own room is that question's answer, and how-tasks-run rightly
		// wins it. The terminal reader is asked for in the words of the thing it
		// reads — a step of a headless run, a node, its turns and tool calls.
		{"how do I see what one step of a headless run did", "running-from-the-terminal"},
		{"how do I read a node's record", "running-from-the-terminal"},
		{"show me the turns and tool calls of one piece of work", "running-from-the-terminal"},
		{"how do I read a headless run's record afterwards", "running-from-the-terminal"},
		{"what have I spent today from the terminal", "running-from-the-terminal"},
		{"how do I retract a lesson codeaf learned", "running-from-the-terminal"},
		{"what is codeaf measured as being good at", "running-from-the-terminal"},
		{"how do I stop a dev server codeaf started", "running-from-the-terminal"},
		{"what background processes are still running", "running-from-the-terminal"},
		{"how do I replay the journal and rebuild the tables", "running-from-the-terminal"},
		{"which commands need no api key", "running-from-the-terminal"},
		// C12 and C18: the plan sign-in must be reachable in the words of both
		// the account a person owns and the terminal door they want to use.
		{"sign in with chatgpt", "models-and-cost"},
		{"use my codex plan", "models-and-cost"},
		// #1383 and #1391: what a Codex model holds, and who answered it.
		{"what context window does a codex model have", "models-and-cost"},
		// DeepSeek's own API reads its own thinking field, and the page that
		// says which word each rung sends is the one a person asking must reach.
		{"does max thinking work on deepseek direct", "models-and-cost"},
		{"which server answered my codex request in the call lines", "sessions-and-rewind"},
		{"connect from the terminal without opening the chat", "running-from-the-terminal"},
		{"how do I read a plan file back as a table", "running-from-the-terminal"},
		{"why does codeaf show --help print a file error", "running-from-the-terminal"},

		// THE WAVE THAT GAVE EVERY TAB ITS OWN CONNECTION. Until it landed, a
		// second conversation on an engine-backed door ENDED the first one, and
		// the corpus said so on four pages. The words below are the ones somebody
		// brings to the new behaviour — the worry before they try it, and the
		// card they are looking at with their finger over ctrl+w.
		{"can I run two chats at the same time", "screen"},
		{"does opening another chat stop the one I am in", "screen"},
		{"will switching tabs cancel my reply", "screen"},
		{"what happens to a running chat when I close its tab", "screen"},
		{"what does keep running do", "screen"},
		{"what is the difference between keep running and stop work", "screen"},
		{"can my dev server stay up after the turn", "kept-running"},
		{"what does allow never restart mean", "kept-running"},
		{"how often is my dev server health checked", "kept-running"},
		{"k doesn't do anything on the close tab card any more", "screen"},
		{"how do I close a tab without stopping the work", "screen"},
		// ctrl+r in /model (internal/tui3's modelrefresh.go), asked the ways
		// somebody meets a list that is missing the model they just read about.
		{"how do I refresh the model list", "commands"},
		{"a new model came out but it is not in /model", "commands"},
		{"the model list is out of date", "commands"},
		{"how old is the model list", "commands"},
		{"fetch the newest models", "commands"},
		{"could not fetch the model list", "commands"},
		{"I pressed 1 on the stop card and it did not stop", "keys"},
		// The one case where the key looked broken and was not: a bare `x` with
		// several rows on screen. The keys page is the page that holds the rule,
		// and the probe is the sentence said at the screen in the moment.
		{"I pressed x and it just typed x", "keys"},
		{"how do I stop a task from the chat without opening it", "keys"},
		{"why does the stop card need enter as well as the number", "keys"},
		{"where did my chat go after I closed its tab", "screen"},
		{"how do I stop just this chat without touching the others", "screen"},

		// The worker harness (internal/manual/chat/worker-harness.md,
		// internal/session's task_run_belt.go, internal/tui3's taskplan.go): a
		// second road for a task and the plan pane a run draws, each asked the
		// way somebody meets it rather than in the machinery's own words.
		{"how do I pause a task", "worker-harness"},
		{"why did __pycache__ files not land in my task's commit", "worker-harness"},
		{"how do I open one part of a run from the side list", "worker-harness"},
		{"can I add a note to a running task", "worker-harness"},
		{"why did the task refuse my cancel", "worker-harness"},
		{"how do I stop a run", "worker-harness"},
		{"does codeaf do commit my changes", "worker-harness"},
		{"how much can a codeaf do run spend without yes-spend", "worker-harness"},
		{"stop it did nothing and the task kept running", "worker-harness"},
		{"what happens to a run's branch after I stop it", "worker-harness"},
		{"what can the task worker actually run", "worker-harness"},
		{"how much will a task cost me", "worker-harness"},
		{"what does codeaf do exit with", "worker-harness"},
		{"does a subtask see my original request", "worker-harness"},
		{"who checks a task's work", "worker-harness"},
		{"why did my task's check say issue_.go does not exist", "worker-harness"},
		{"why was no fix task started for a check", "worker-harness"},
		{"why do the step numbers skip", "worker-harness"},
		{"a step is missing and the cd at the front of the command is gone", "worker-harness"},
		{"a line under steps says refused with no number in front", "worker-harness"},
		{"why is there no output under a step on the run's page", "worker-harness"},
		{"why did my task stop on its own", "worker-harness"},
		{"my task stopped and I did not stop it", "worker-harness"},
		{"the task says the same command came back with the same answer", "worker-harness"},
		// The same law's note, asked from the waiting side: a worker
		// watching something the plan does not name is the shape the note was
		// written for, and these are the words of a person holding it.
		{"my task is waiting on a build outside the plan", "worker-harness"},
		// A program's task page (internal/tui3's taskconversation.go), asked
		// the way somebody meets it: a page that is not the list of steps every
		// other task opens on, and the exchange they are watching on it.
		{"what is the program saying to the model on its task page", "worker-harness"},
		{"what does the delegate's task page show", "worker-harness"},
		{"can I leave a note for the delegate", "worker-harness"},
		{"what are the words down the side of a program's task page", "worker-harness"},
		{"what does ctrl+y do on a program's page", "keys"},
		// Notes as a channel rather than a log (internal/run's note channel and
		// the chat's own `tasks` listing): whether the note was read, when, and
		// where anyone else can see it. The first four are the question a person
		// asks after typing into the note box and watching nothing happen.
		{"does the worker actually read the note I left", "worker-harness"},
		{"when does a task read a note", "worker-harness"},
		{"I left a note and the task ignored it", "worker-harness"},
		{"can a note change what a task is supposed to do", "worker-harness"},
		{"where do I see the notes on a run", "worker-harness"},
		{"why didn't the chat know about the note", "worker-harness"},
		{"can one task tell another task something", "worker-harness"},
		// The plan the conversation reads when you speak: the questions of
		// somebody who has just changed their mind with work in flight.
		{"I changed my mind while work was underway", "worker-harness"},
		{"does the chat know what is running while I talk to it", "worker-harness"},
		{"it kept going after I said to skip that part", "worker-harness"},
		{"how do I drop work I no longer want", "worker-harness"},
		// #1430: the engine's own account of itself, the window that will not
		// let go, and the time limit that now closes the window.
		{"which engine process is holding my folder", "staying-on-that-machine"},
		{"the other window will not let go of my conversation", "home"},
		{"does max-hours close the window when the time runs out", "starting-codeaf"},
		{"does the Model Pool choose my task models", "running-from-the-terminal"},
		{"what does codeaf pool status show", "running-from-the-terminal"},
		{"how many tasks can a bash run split into", "tasks"},
		{"what does the task proposal card look like", "tasks"},
		{"why did team_start not ask me first", "team-manager"},
		{"why did setup show only one screen", "getting-started"},
		{"enter on the setup model list when nothing matches", "getting-started"},
		{"clicking and scrolling on the setup screen", "getting-started"},
		{"why the setup only lists free models", "getting-started"},
		{"why the setup examples change every three seconds", "getting-started"},
		{"asking what a quoted /task command does", "commands"},
		{"how to turn telemetry off now", "running-from-the-terminal"},
		// THE CHECKED-RESULTS MAP, asked the way somebody choosing a model asks it.
		{"which model passes its tests most often", "running-from-the-terminal"},
		{"what has each model proven with checks", "running-from-the-terminal"},
		{"where are my cleared drafts", "commands"},
		{"what does /workspace path do", "commands"},
		// A DROP DELETES THE JOB'S LOCAL WORK, asking first when there is some,
		// and a start checks the one issue on GitHub.
		{"bring back a dropped factory job", "factory"},
		{"what happens to a running factory job when I quit codeaf", "factory"},
		{"send work to the factory from Jira", "factory"},
		{"how do I connect GitHub in the app without Terminal", "factory"},
		{"what does the one-time code for GitHub sign-in mean", "factory"},
		{"which permissions does a GitHub token for the factory need", "factory"},
		{"how do I add a factory job from a script", "factory"},
		{"what does POST /api/intake take", "factory"},
		{"codeaf factory add", "factory"},
		{"can I send work to the factory with curl or Zapier", "factory"},
		{"what is running in the factory and what did we ship today", "factory"},
		{"what is the factory manager in the factory team", "factory"},
		{"the factory manager says my job is following its pull request", "factory"},
		{"start the oldest p1 job", "factory"},
		{"the manager said nothing was waiting but merge pull request was on screen", "factory"},
		{"why is there a step called immediately in my job", "factory"},
		{"the manager refused to add my step, it says it has no name of its own", "factory"},
		{"I sent the same ticket twice to the factory", "factory"},
		{"will my go-ahead start jobs when the app is closed", "factory"},
		{"why did a job not start after the job it waits on merged", "factory"},
		{"rules for every repository in the factory", "factory"},
		{"make the factory ask before it touches auth", "factory"},
		{"why did Auto stop at the plan saying a rule asks first", "factory"},
		// WHO MAY PASS AN APPROVE STEP, asked the way an owner asks it.
		{"make only a person able to approve the plan", "factory"},
		{"let the manager pass the approval when the plan touches few files", "factory"},
		{"who passed the approve step and when", "factory"},
		{"stop the plan from changing the pipeline steps", "factory"},
		{"send Jira tickets to a repository with a routing rule", "factory"},
		{"route inbox work to a pipeline and start it by itself", "factory"},
		{"make a new pipeline for docs jobs", "factory"},
		// Contract P4: These questions must find the factory's pipeline guidance.
		{"my factory.yaml pipeline is ignored", "factory"},
		{"jobs run the built-in steps instead of my pipeline", "factory"},
		{"what is the issues key in factory.yaml", "factory"},
		{"reuse a pipeline across repos", "factory"},
		{"where are my pipelines kept", "factory"},
		{"which pipeline wins, the repo's or the library's", "factory"},
		{"does priority change which factory job runs next", "factory"},
		{"why did a newer p0 job run before the older ones", "factory"},
		{"who can change the routing rules", "factory"},
		{"can a routing rule ask the AI whether a ticket is a small bug fix", "factory"},
		{"what does couldn't judge mean on a job", "factory"},
		{"test these rules before saving them", "factory"},
		{"make the factory start issues by itself", "factory"},
		{"can an AI filter decide which tickets the factory starts", "factory"},
		{"what does the factory filter charge on spending", "factory"},
		{"what does pick up issues do", "factory"},
		{"my Jira ticket says waiting for a repository, how do I give it one", "factory"},
		{"a routing rule says the repository has no pipeline", "factory"},
		{"do routing rules still work with pick up issues off", "factory"},
		{"swap a queued job's pipeline", "factory"},
		{"does dropping a factory job delete its branch", "factory"},
		{"drop a factory job that has uncommitted changes", "factory"},
		{"the factory says my issue was closed on GitHub so it wasn't started", "factory"},
		{"check GitHub now in the factory", "factory"},
		// A STOP IS A FACT ON THE JOB, and a start after it begins again.
		{"I stopped a factory job, what happens when I start it again", "factory"},
		{"undo a stop of a factory job", "factory"},
		{"run again a stopped factory job", "factory"},
		{"the factory says my job was dropped, can it be restarted", "factory"},
		// BRING BACK IS A FRESH START: the earlier conversation is deleted.
		{"I brought back a dropped factory job and the old conversation is still there", "factory"},
		// A RUN CLONES A REPOSITORY IT HAS NO CHECKOUT OF, and a start is
		// refused only when it cannot.
		{"the factory says my repository isn't checked out on this machine", "factory"},
		{"does the factory clone a private repository it has no checkout of", "factory"},
		{"factory start refused, not checked out, connect GitHub so the factory can clone it", "factory"},
		// A HOLD SAYS ITS REASON, and the runner without GitHub says what waits.
		{"why is my agent-ready issue held and not starting", "factory"},
		{"what does Held at import mean on an issue", "factory"},
		{"the issue says Held: pick-up is off", "factory"},
		{"the Computers page says GitHub isn't connected", "factory"},
		{"does the runner work before I connect GitHub", "factory"},
		// WHAT A STEP FOUND REACHES THE STEPS AFTER IT: the plan whole, the
		// files it names, every claim so far.
		// JIRA TICKETS ARE WORK: connected with an API token and a JQL, polled,
		// matched to a repository through the jira-project label, answered with
		// a comment carrying the pull request's link.
		{"how do I connect Jira to the factory", "factory-jira"},
		{"can Jira tickets become factory jobs", "factory-jira"},
		{"which Jira tickets does the factory pick up", "factory-jira"},
		{"what JQL should I write for the factory", "factory-jira"},
		{"will codeaf comment on the Jira ticket with the PR link", "factory-jira"},
		{"how do I disconnect Jira", "factory-jira"},
		{"does the Jira connection use webhooks", "factory-jira"},
		{"send one Jira project to one repository", "factory-jira"},
		{"what does Jira priority Highest become in the factory", "factory-jira"},
		{"does codeaf work with Jira Server or Data Center", "factory-jira"},
		// ASK AI IN THE JOBS SEARCH BAR: by meaning, two passes, a cost before
		// it runs, saved as a view whose refresh reuses its answers.
		{"can the factory search find issues by meaning, not just title words", "factory-ai-search"},
		{"find all jobs related to exports with AI", "factory-ai-search"},
		{"how does the AI search decide an issue matches", "factory-ai-search"},
		{"what does an AI search of the jobs cost", "factory-ai-search"},
		{"is there a spending cap or limit on an AI search", "factory-ai-search"},
		{"save an AI search as a view", "factory-ai-search"},
		{"does a saved AI view check new issues by itself", "factory-ai-search"},
		// THE TRIGGER API: AgentField only, a message from outside read
		// as a comment, the status of a job: none of it is an HTTP door or a
		// webhook any more, and every one is answered by AgentField's page.
		{"how do I connect my own tool to the factory", "factory-agentfield"},
		{"can I add an AgentField trigger from the app", "factory-agentfield"},
		{"route jobs to an AgentField reasoner with no repository", "factory-agentfield"},
		{"is there an SDK for the factory", "factory-agentfield"},
		{"send a comment to a job from outside", "factory-agentfield"},
		{"the engine restarted, did my AgentField execution fail", "factory-agentfield"},
		{"how does my tool add more details to a factory job it filed", "factory-agentfield"},
		{"check the status of a factory job from my script", "factory-agentfield"},
		{"set a webhook for a source", "factory-agentfield"},
		{"which webhook events does the factory send", "factory-agentfield"},
		{"how do I verify the factory webhook signature", "factory-agentfield"},
		{"what happens if my webhook endpoint is down", "factory-agentfield"},
		{"can I give a tool a token that only files its own tickets", "factory-agentfield"},
		// THE FACTORY IS AN AGENTFIELD NODE: AgentField's triggers are its
		// intake, translated per source, completed with the pull request.
		{"how do I connect AgentField to the factory", "factory-agentfield"},
		{"can I approve an AgentField plan from a team factory on another computer", "factory-agentfield"},
		{"answer an AgentField approval from a desk attached to a remote factory", "factory-agentfield"},
		{"register the factory on the AgentField control plane", "factory-agentfield"},
		{"can a Linear issue start a factory job through AgentField", "factory-agentfield"},
		{"trigger factory work from Sentry", "factory-agentfield"},
		{"can a Slack message become a factory job", "factory-agentfield"},
		{"can a pipeline step run a reasoner on AgentField", "factory-agentfield"},
		{"approve the plan an AgentField run asks about", "factory-agentfield"},
		{"why did my AgentField step fail and open no pull request", "factory-agentfield"},
		// THE APP'S EDITOR GIVES AN AGENTFIELD STEP ITS INPUT (WorkAF r10).
		{"how do I set plan_review on an AgentField step in the pipeline editor", "factory-agentfield"},
		{"give a reasoner a field the job does not fill in the app", "factory-agentfield"},
		{"merge says no approved commit is recorded for my AgentField job", "factory-agentfield"},
		{"ask for changes to the AgentField plan", "factory-agentfield"},
		{"an AgentField step asked a question, who answers it", "factory-agentfield"},
		{"why do the parallel AgentField steps all have the same name", "factory-agentfield"},
		{"does an AgentField cron trigger make a job", "factory-agentfield"},
		{"why didn't my AgentField trigger make a job", "factory-agentfield"},
		{"what source name does AgentField work get in routing rules", "factory-agentfield"},
		{"does the AgentField execution get the pull request link", "factory-agentfield"},
		{"what happens to a GitHub webhook from AgentField", "factory-agentfield"},
		{"how is the AgentField node protected, does it check a secret", "factory-agentfield"},
		{"add an AgentField trigger that targets the factory", "factory-agentfield"},
		{"disconnect AgentField", "factory-agentfield"},
		{"can a routing rule run jobs on the organization's own agent", "factory-agentfield"},
		{"does the factory write step see the whole plan", "factory-stage-conversations"},
		{"does the proof step know what earlier steps claimed", "factory-stage-conversations"},
		{"ask the manager for changes to a waiting plan", "factory-stage-conversations"},
		{"how do I search my tasks or filter them by state", "organization-workstream-tasks"},
		{"where did Add a step go on a task", "organization-workstream-tasks"},
		{"what is in a task's more menu", "organization-workstream-tasks"},
		{"how do I add a task by hand in a workstream", "organization-workstream-tasks"},
		{"Afi's draft came out as one line with Open instead of a comment", "organization-workstream-tasks"},
		// BLIND PASS-THROUGH: with hosted sync storage off a chat still moves between
		// paired computers while both are running codeaf. The words are the wish
		// (move it without storage), the worry (does the other one have to be on),
		// the refusal sentence they will read, and the one row that looks wrong.
		{"can I move a chat without sync storage", "continuing-a-chat-on-another-computer"},
		{"does my other computer need to be on to continue a chat", "continuing-a-chat-on-another-computer"},
		{"how do I turn off blind pass-through", "continuing-a-chat-on-another-computer"},
		{"why does a chat show as untitled on my other computer", "continuing-a-chat-on-another-computer"},
		{"continue here says another computer is not on right now", "continuing-a-chat-on-another-computer"},
		{"what is blind pass-through mode", "continuing-a-chat-on-another-computer"},
		{"CODEAF_PASSTHROUGH", "continuing-a-chat-on-another-computer"},
		{"can a third computer take a chat from my second one while the first is off", "continuing-a-chat-on-another-computer"},
		{"what still waits for sync storage approval when blind pass-through is on", "continuing-a-chat-on-another-computer"},
		{"does the sync service store my chat when I move it without sync storage", "relay-what-it-stores-and-sees"},
		{"does the relay keep my chats if I don't have sync storage", "relay-what-it-stores-and-sees"},
		{"what does the sync storage is off notice in a chat say when blind pass-through is on", "starting-codeaf"},
		{"does the blind pass-through switch still apply on a computer that already shared a chat", "continuing-a-chat-on-another-computer"},
		{"why can't I move a chat when my other computer is off", "continuing-a-chat-on-another-computer"},
		{"move a chat to my other computer without sync storage approval", "continuing-a-chat-on-another-computer"},
		// THE CHAT'S SECRET FILES MOVE WITH IT BY BLIND PASS-THROUGH. The wish (do
		// they come), the worry (is a secret leaving my computer), and the symptom a
		// person sees first: git on the second computer lists the .env files as
		// deleted. The page that answers all three is the continuing-a-chat guide.
		{"do my .env files move to my other computer", "continuing-a-chat-on-another-computer"},
		{"will my secrets come with the chat without sync storage", "continuing-a-chat-on-another-computer"},
		{"why does git show my env files deleted after I moved a chat", "continuing-a-chat-on-another-computer"},
		{"are my .env files sent through the sync service when sync storage is off", "continuing-a-chat-on-another-computer"},
		// What the sync service is told about a chat in pass-through, and the one
		// verb that waits for storage because it would leave message text there.
		{"what does the sync service record about my chat in blind pass-through", "relay-what-it-stores-and-sees"},
		{"does the sync service see my chat title or folder name when I move a chat without sync storage", "relay-what-it-stores-and-sees"},
		{"why can't I message a chat on another computer while sync storage is off", "desktop-sync"},
		{"Sync storage is off for this account, so a message can't wait for another computer", "desktop-sync"},
		// The organization's own relay (organization-relay.md): the team stack runs
		// one, `codeaf pair --org` looks it up, and a relay named outright still wins.
		{"does my organization run its own relay", "organization-relay"},
		{"what is a self-hosted team relay", "organization-relay"},
		{"how do I pair my computers through my company's relay", "organization-relay"},
		{"what does codeaf pair --org do", "organization-relay"},
		{"pair --org says my organization does not run a relay for my computers", "organization-relay"},
		{"how do I make my team's hosted stack run a relay for everyone in it", "organization-relay"},
		{"what is CODEAF_ORG_RELAY_URL", "organization-relay"},
		{"does my organization's relay keep my chats", "organization-relay"},
		{"can a stranger use my team's relay", "organization-relay"},
		{"can I still use my own relay if my organization has one", "organization-relay"},
		// Remote control (internal/manual/chat/remote-control.md): working in a chat
		// another of the person's computers is running, without moving it.
		{"how do I see my chat from my other computer", "remote-control"},
		{"can I drive a chat on my desktop from my laptop without moving it", "remote-control"},
		{"open a chat that is running on another computer live", "remote-control"},
		{"why can't I type in a chat that is running on my other computer", "remote-control"},
		{"what does watch only mean", "remote-control"},
		{"who has the keyboard when two computers have the same chat open", "remote-control"},
		{"my desktop went offline while I was looking at its chat", "remote-control"},
		{"my live view says my desktop turned remote control off", "remote-control"},
		{"does remote control work when relay storage is off", "remote-control"},
		{"how do I stop my laptop from controlling my desktop's chats", "remote-control"},
		{"can the relay read what I type on my other computer", "remote-control"},
		{"why was I disconnected after ten minutes", "remote-control"},
		{"it says daily limit and watch only", "remote-control"},
		{"how do I turn remote control on", "remote-control"},
		{"what is the difference between remote control and move here", "remote-control"},
		{"can my laptop answer a question that is waiting on my desktop", "remote-control"},
		{"remote control says restart codeaf on the other computer", "remote-control"},
		{"do I need to restart codeaf after I turn remote control on", "remote-control"},
		{"I turned remote control on in settings but enter still asks to move the chat", "remote-control"},
		{"does remote control work for the chats in my organization", "remote-control"},
		{"my organization's chat is open on two of my computers and I cannot tell which one has the keyboard", "remote-control"},
		{"my codeaf chat --org window lost its connection when my laptop went to sleep", "organization-hosted-sessions"},
		{"in a shared hosted chat who is typing right now", "organization-hosted-sessions"},
		{"after I open a chat live from my other computer Home's project is a folder that does not exist on this computer", "remote-control"},
		{"does opening a chat live change the project on home", "remote-control"},
		{"is remote control the same as codeaf serve and --at", "remote-control"},
		// The direct road (the same page): two computers on one network connect
		// without the relay, what /status says, and the switches that govern it.
		{"does my remote view go through the relay", "remote-control"},
		{"can my two computers connect directly", "remote-control"},
		{"how do I see if remote control is direct", "remote-control"},
		{"make remote control only use the relay", "remote-control"},
		{"what is STUN and does codeaf contact Google", "remote-control"},
		{"why does status say live direct", "remote-control"},
		{"does remote control work on a network that blocks UDP", "remote-control"},
		// The desktop's own switch (desktop-sync.md): where it is and why it says restart.
		{"how do I turn on remote control in the desktop app", "desktop-sync"},
		{"the Remote control switch in the desktop settings says restart", "desktop-sync"},
		{"Remote control is set by CODEAF_REMOTE_CONTROL and the switch is greyed out", "desktop-sync"},
		// The keyboard of a chat the desktop runs (desktop-sync.md): who is typing, and Type here.
		{"my desktop chat says Typing from another computer now and I can't type", "desktop-sync"},
		{"how do I take the keyboard back in the desktop app from my other computer", "desktop-sync"},
		{"what does the Type here button do in the desktop", "desktop-sync"},
		// A new chat on another computer's Home (remote-control.md): when the row first appears.
		{"my new chat does not show on my other computer while its first message is still running", "remote-control"},
		{"when does a chat appear on my other computer's Home with remote control on", "remote-control"},
		// Sharing and moving inside an organization: roles, grants, the
		// operator's policy, a shared chat read-only, move against share, an
		// expiry, and Afi's pane and a task's conversation as sessions.
		{"can I share a chat with a teammate so they can read it", "organization-sharing"},
		{"what is the difference between the view comment edit and full roles", "organization-sharing"},
		{"who can change the organization's sharing rules", "organization-sharing"},
		{"does the operator see a chat I shared with only one person", "organization-sharing"},
		{"can the person I shared my chat with type into it", "organization-sharing"},
		{"is moving a chat the same as sharing it", "organization-sharing"},
		{"move my chat from my space into a workstream", "organization-sharing"},
		{"why can't I move a chat that is answering me", "organization-sharing"},
		{"can someone I shared my chat with move it to another workstream", "organization-sharing"},
		{"how do I let people with manage permission move chats in the organization policy", "organization-sharing"},
		{"can I give someone access until a date, and what happens when it ends", "organization-sharing"},
		{"can I share my Afi pane with someone in the organization", "organization-sharing"},
		{"what is a grant on a workstream and who may add one", "organization-sharing"},
		{"are my chats private by default in a shared workstream", "organization-sharing"},
		{"can other people in the workstream see the title of my chat", "organization-sharing"},
		{"how do I make a bot token for a script that calls the organization server", "organization-sharing"},
		{"can a bot do more than the person who made it", "organization-sharing"},
		{"what happens to a bot when its creator is removed from the organization", "organization-sharing"},
		{"does a request from the server's own computer have to sign in on a team factory", "factory"},
		{"what does loopback_trust do", "factory"},
		{"is a request through a reverse proxy on the same machine treated as local", "factory"},
		{"can a runner on the same machine as my team server attach without a token", "factory"},
		{"my new repository is not in Add repos, I created it on GitHub just now", "factory"}, // Contract M1.
		// Joining, living in and hosting an organization, in the words of the
		// person who joins one and of the person who runs one.
		{"can my admin read my chats", "organization-hosted-sessions"},
		{"can a hosted chat reach the cloud metadata address", "organization-hosted-sessions"},
		{"can a chat on the organization's server connect to other services on my network", "organization-hosted-sessions"},
		{"can a hosted chat reach other machines on my company network", "organization-hosted-sessions"},
		{"is there a disk or memory limit for each hosted chat", "organization-hosted-sessions"},
		{"why can't my hosted chat run pytest or pip install", "organization-hosted-sessions"},
		{"what tools does a hosted chat have installed", "organization-hosted-sessions"},
		{"does a factory job count toward the organization's spending limit", "organization-hosted-sessions"},
		{"why is the spend table lower than my openrouter bill", "organization-hosted-sessions"},
		{"what happens to the shares someone holds when I remove them from the organization", "inviting-people"},
		{"what happens to a person's chats when I remove them while the chat machine is down", "organization-hosted-sessions"},
		{"why does my chat say it is already making as many requests as it may at once", "organization-hosted-sessions"},
		{"can a bot with view scope start a hosted chat", "organization-hosted-sessions"},
		{"can my company's IT see my conversations in the organization", "organization-hosted-sessions"},
		{"who pays for a shared chat", "organization-hosted-sessions"},
		{"who pays for a chat I shared with a teammate", "organization-hosted-sessions"},
		{"how do I join my company's codeaf", "organization-start"},
		{"I got an invite link from my company, what do I do with it", "organization-start"},
		{"how do I switch between my personal account and my company's organization", "organization-hosted-sessions"},
		{"does a chat I start in the organization's window run on my laptop", "organization-hosted-sessions"},
		{"what happens to my chat if the organization's server is down", "organization-hosted-sessions"},
		{"can the organization see the chats in my personal account", "organization-hosted-sessions"},
		{"how do I host my own codeaf organization with docker compose", "organization-start"},
		{"can I run the organization's server on Railway", "organization-start"},
		{"where is the operator's guide for running an organization", "organization-start"},
		{"how do I give a teammate read-only access to my hosted chat", "organization-hosted-sessions"},
		{"can a teammate send messages in my chat while I am using it", "organization-hosted-sessions"},
		{"what is the sandbox around a hosted chat", "organization-hosted-sessions"},
		{"can I add my own API key to the organization's chats", "organization-hosted-sessions"},
		// The Compose walk as a stranger: a person with no desktop app, and an operator with no domain.
		{"how do I join an organization from the terminal without the desktop app", "organization-hosted-sessions"},
		{"where do I get the sign-in token for codeaf chat --org", "organization-hosted-sessions"},
		{"how do I sign in again to my organization from the command line", "organization-hosted-sessions"},
		{"can I try an organization on one machine without a domain name", "organization-start"},
		// A hosted chat's project is one fact, however it was filed.
		{"can I start a hosted chat in a project or move it to another project", "organization-hosted-sessions"},

		// codeaf exec's scratch folders and a person's git status (#1758).
		{"codeaf exec left .codeaf/trace and .obs as untracked files in my git repository", "running-from-the-terminal#Why codeaf exec leaves .codeaf and .obs in my git repository — where exec keeps its scratch"},
		{"why does git status show .codeaf after codeaf exec", "running-from-the-terminal#Why codeaf exec leaves .codeaf and .obs in my git repository — where exec keeps its scratch"},
	}
	for _, ask := range asked {
		page, title, _ := strings.Cut(ask.page, "#")
		found := Chat().Search(ask.question, DefaultResults)
		if len(found) == 0 {
			t.Errorf("%q reaches nothing in the chat manual", ask.question)
			continue
		}
		var reached bool
		for _, section := range found {
			if section.Page == page && (title == "" || section.Title == title) {
				reached = true
				break
			}
		}
		if !reached {
			pages := make([]string, 0, len(found))
			for _, section := range found {
				name := section.Page
				if title != "" {
					name += "#" + section.Title
				}
				pages = append(pages, name)
			}
			t.Errorf("%q should reach %s; it reached %v", ask.question, ask.page, pages)
		}
	}
}

// The retired crew rows, asked in a person's own words. Both questions used to
// land on pages that named the row without explaining it; the answers live in
// the crew section under the retired rows' own words, so the probe pins the
// exact section rather than just the page.
func TestTheRetiredCrewRowQuestionsReachTheirOwnSections(t *testing.T) {
	for _, probe := range []struct{ question, page, title string }{
		{"what does model family mean", "models-and-cost", "The model family row"},
		{"what does picked from learn mean", "models-and-cost", "Picked from table, catalog or learn"},
	} {
		found := Chat().Search(probe.question, DefaultResults)
		reached := false
		where := make([]string, 0, len(found))
		for _, section := range found {
			where = append(where, section.Page+" · "+section.Title)
			if section.Page == probe.page && strings.Contains(section.Title, probe.title) {
				reached = true
			}
		}
		if !reached {
			t.Errorf("%q does not reach %s · %q; it reached %v", probe.question, probe.page, probe.title, where)
		}
	}
}

// Contract M1: The exact question reaches the recovery steps, and the refresh
// section explains how a picker request fits with the ordinary cache interval.
func TestNewRepositoryInAddReposHelp(t *testing.T) {
	chat := Chat()
	for _, tc := range []struct {
		question string
		heading  string
		facts    []string
	}{
		{
			"my new repository is not in Add repos, I created it on GitHub just now",
			"my new repository is not in Add repos",
			[]string{"restarted", "repository not found"},
		},
		{
			"when does the factory repository list refresh available_read_at",
			"factory repository list refresh",
			[]string{"five minutes", "30 seconds", "factory.repos_refresh"},
		},
	} {
		found := false
		for _, section := range chat.Search(tc.question, DefaultResults) {
			if section.Page != "factory" || !strings.HasPrefix(section.Title, tc.heading) {
				continue
			}
			found = true
			for _, fact := range tc.facts {
				if !strings.Contains(section.Body, fact) {
					t.Errorf("%q omits %q", section.Title, fact)
				}
			}
			break
		}
		if !found {
			t.Errorf("%q did not reach %q", tc.question, tc.heading)
		}
	}
}

// Contract M1: The Homebrew question reaches the section that explains the login PATH probe.
func TestTheDesktopAppHomebrewQuestionReachesLoginPathGuidance(t *testing.T) {
	for _, section := range Chat().Search(desktopHomebrewQuestion, DefaultResults) {
		if section.Page == "running-from-the-terminal" && strings.Contains(section.Body, "$SHELL -l -c") {
			return
		}
	}
	t.Errorf("%q did not reach the desktop login PATH guidance", desktopHomebrewQuestion)
}

// #1351: a worker given a repository deleted its `.git` and the folder guard let
// it, because `.git` is inside the folder it was given. The guard now refuses
// replacing the folder's own git metadata, and the questions a person asks
// after seeing that, or before trusting `--dir`, must reach the sections that
// say so: in their words, with the refusal quoted and the shapes named.
func TestTheGitMetadataQuestionsReachTheSectionsThatRefuseIt(t *testing.T) {
	asked := []struct {
		question string
		page     string
		title    string
		says     []string
	}{
		{
			question: "can a task delete my repository's .git",
			page:     "permissions",
			title:    "Can a task delete my repository's .git or its history",
			says:     []string{"is outside your copy", "rm -rf .git", "codeaf do --dir", "git commit", "exits\n**incomplete** (status 2)"},
		},
		{
			question: "can work in a folder delete its .git history",
			page:     "choosing-a-folder",
			title:    "Can work in a folder delete its .git",
			says:     []string{"is outside your copy", "codeaf do --dir", "rm -rf ."},
		},
	}
	for _, ask := range asked {
		reached := false
		for _, section := range Chat().Search(ask.question, DefaultResults) {
			if section.Page != ask.page || !strings.Contains(section.Title, ask.title) {
				continue
			}
			reached = true
			for _, needle := range ask.says {
				if !strings.Contains(section.Body, needle) {
					t.Errorf("%q reached %q but its body omits %q", ask.question, section.Title, needle)
				}
			}
		}
		if !reached {
			found := Chat().Search(ask.question, DefaultResults)
			where := make([]string, 0, len(found))
			for _, section := range found {
				where = append(where, section.Page+" · "+section.Title)
			}
			t.Errorf("%q does not reach %s · %q; it reached %v", ask.question, ask.page, ask.title, where)
		}
	}
}

// Contract C7: The question about wiping a protected folder reaches the
// section that explains the hard refusal and the approval of other removals.
func TestProtectedDeletionQuestionReachesItsPermissionsSection(t *testing.T) {
	question := "can the agent run rm -rf / or delete my home folder with no Approve button"
	for _, section := range Chat().Search(question, DefaultResults) {
		if section.Page != "permissions" || !strings.HasPrefix(section.Title, "Can the agent run rm -rf / or delete my home folder") {
			continue
		}
		for _, phrase := range []string{"every approval mode", "`--yolo`", "`!` commands", "There is no Approve option.",
			"`rm --no-preserve-root`", "`find ... -delete`", "`rm -rf /var/tmp/x`", "`rm -rf build`"} {
			if !strings.Contains(section.Body, phrase) {
				t.Errorf("the protected-deletion section omits %q", phrase)
			}
		}
		return
	}
	t.Fatalf("%q did not reach the protected-deletion section", question)
}

func TestMemoryTabNameAndMemoriesQuestions(t *testing.T) {
	for _, name := range Chat().Pages() {
		page, _ := Chat().Page(name)
		page = strings.Join(strings.Fields(page), " ")
		if strings.Contains(page, "Memories tab") || strings.Contains(page, "memories tab") {
			t.Errorf("%s calls the Memory tab Memories", name)
		}
	}
	for _, question := range []string{"where are my memories", "how do I see what codeaf remembers about me"} {
		found := false
		for _, section := range Chat().Search(question, DefaultResults) {
			if section.Page == "what-i-remember" && strings.Contains(section.Body, "Memory") {
				found = true
			}
		}
		if !found {
			t.Errorf("%q did not reach the Memory answer", question)
		}
	}
}

func TestTaskLandingManualMatchesFoldedPresentation(t *testing.T) {
	page, ok := Chat().Page("tasks")
	if !ok {
		t.Fatal("missing tasks page")
	}
	for _, obsolete := range []string{"✓ 3 tasks done", "✕ N tasks landed", "? N tasks landed", "report under the second card", "a **second** card"} {
		if strings.Contains(page, obsolete) {
			t.Errorf("task manual still promises %q", obsolete)
		}
	}
	for _, fact := range []string{"background work · N tasks · ctrl+e", "named task row", "branch kept · <branch>"} {
		if !strings.Contains(page, fact) {
			t.Errorf("task manual does not explain %q", fact)
		}
	}
}

// #1454: task.parallel is on the Tasks tab as `tasks at once`, not under
// Spending. This checks the retrieved section's answer rather than only its
// page, so restoring the former category cannot leave the retrieval gate green.
func TestTaskParallelQuestionReachesItsCorrectedSettingsLocation(t *testing.T) {
	const (
		question = "where is task.parallel"
		title    = "How many tasks run at once"
	)
	for _, section := range Chat().Search(question, DefaultResults) {
		if section.Page != "tasks" || !strings.Contains(section.Title, title) {
			continue
		}
		if !strings.Contains(section.Body, "under Tasks as `tasks at once`") {
			t.Errorf("task.parallel answer omits its visible settings location: %s", section.Body)
		}
		if strings.Contains(section.Body, `category "spending"`) {
			t.Errorf("task.parallel answer still names the former category: %s", section.Body)
		}
		return
	}
	t.Fatalf("%q did not reach tasks · %q", question, title)
}

// #1469: home listed waiting standing orders without their due time, and a person
// asking when one goes off there had to be sent to the standing place for it.
// Standing orders are automations now (automations.md), and home's `automations`
// panel draws when each one goes off next, in the sentence under the cursor — so
// the question, asked in the old words and in the new ones, must reach the
// section that says where that is read, and never a promise home does not keep.
func TestHomeAutomationQuestionFindsWhenItGoesOffNext(t *testing.T) {
	const says = "the sentence `/automations` draws, which says when it goes"
	for _, asked := range []string{
		"when does a standing order go off on home",
		"when does my reminder go off on home",
	} {
		reached := false
		for _, section := range Chat().Search(asked, DefaultResults) {
			if strings.Contains(section.Body, says) {
				reached = true
				break
			}
		}
		if !reached {
			t.Errorf("%q does not reach the section that says where home shows when an automation goes off next", asked)
		}
	}
}

// People should be told when a provider skips the key box and when its list
// can fill before they press refresh, at either manual door they may reach.
func TestManualDescribesProviderKeyAndFirstModelFetch(t *testing.T) {
	cases := []struct {
		page, title, want string
	}{
		{"commands", "/connect — your connected accounts", "401 or 403"},
		{"services", "Connect a provider — what is asked for, and what codeaf checks before it saves anything", "401 or 403"},
		{"commands", "What the model picker lists, and what it will not do", "empty cached list"},
		{"models-and-cost", "Why left and right arrows do the wrong thing in the model picker — the caret and the providers share one pair of keys", "empty cached list"},
	}
	for _, check := range cases {
		found := false
		for _, section := range Chat().Sections() {
			if section.Page == check.page && section.Title == check.title {
				found = true
				if !strings.Contains(section.Body, check.want) {
					t.Errorf("%s/%s does not explain %q", check.page, check.title, check.want)
				}
				break
			}
		}
		if !found {
			t.Errorf("manual section %s/%s is missing", check.page, check.title)
		}
	}
}

// The ordinary task's Spending row stays as written, but each general page
// must point to the separate ceiling before it can answer for senior-dev.
func TestGeneralTaskCostPagesNameSeniorDevCeiling(t *testing.T) {
	pages := flatChatPages(t)
	for _, name := range []string{"tasks", "models-and-cost", "commands"} {
		page := pages[name]
		if !strings.Contains(page, "ordinary `/task`") || !strings.Contains(page, "senior-dev") || !strings.Contains(page, "ceiling") {
			t.Errorf("%s does not distinguish the ordinary task row from senior-dev's ceiling", name)
		}
	}
}

// A senior-dev run in a folder with nothing to check ends saying so, where it
// once said the project's build and tests passed. Whoever reads that ending, or
// doubts an older one, asks in these words and must reach the section that says
// what was checked.
func TestSeniorDevNothingToRunQuestionsReachItsSection(t *testing.T) {
	for _, asked := range []string{
		"senior-dev says the project has no build or tests it could find to run",
		"senior-dev found no build or tests to run",
		"my folder only has a README, did senior-dev check its change",
		"senior-dev said the build and tests passed but my folder has no tests",
	} {
		found := false
		for _, section := range Chat().Search(asked, DefaultResults) {
			if section.Page == "senior-dev" && strings.Contains(section.Title, "found no build or tests to run") {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%q does not reach the section on a folder with nothing to run", asked)
		}
	}
}

// TestC13UpdateQuestionsReachTheNewManualSection proves C13.
func TestC13UpdateQuestionsReachTheNewManualSection(t *testing.T) {
	for _, asked := range []string{
		"is there a newer version",
		"how do I update codeaf",
		"update codeaf",
		"it says a new version is out every time I start",
	} {
		found := false
		for _, section := range Chat().Search(asked, DefaultResults) {
			if section.Page == "running-from-the-terminal" && strings.Contains(section.Title, "newer version") {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%q does not reach the update section", asked)
		}
	}
}

// V9: The devaf, side-by-side, and dev-update questions reach the terminal
// manual page that documents those installation and update contracts.
func TestV9DevafQuestionsReachTheTerminalManual(t *testing.T) {
	for _, asked := range []string{
		"how do I install the latest dev build beside my codeaf",
		"what is devaf",
		"devaf",
		"can I run two versions of codeaf side by side",
		"how do I keep my dev build up to date",
	} {
		var reached bool
		for _, section := range Chat().Search(asked, DefaultResults) {
			if section.Page == "running-from-the-terminal" {
				reached = true
				break
			}
		}
		if !reached {
			t.Errorf("%q does not reach running-from-the-terminal", asked)
		}
	}
}

// C24: Staging installer and cadence questions reach the terminal manual section.
func TestC24StageafQuestionsReachTheTerminalManual(t *testing.T) {
	for _, asked := range []string{"what is stageaf", "stageaf", "how do I install the staging build", "how often does staging update"} {
		var reached bool
		for _, section := range Chat().Search(asked, DefaultResults) {
			if section.Page == "running-from-the-terminal" {
				reached = true
				break
			}
		}
		if !reached {
			t.Errorf("%q does not reach running-from-the-terminal", asked)
		}
	}
}

func TestTheServicesPageNamesCustomListingDiscoveryAndDisconnectConfirmation(t *testing.T) {
	page, ok := Chat().Page("services")
	if !ok {
		t.Fatal("services page is missing")
	}
	for _, sentence := range []string{
		"enter again to disconnect",
		"the disconnected sentence first and then says",
		"A direct-provider row and status line draw no `via` at all and open no host\nsheet",
		"That name is the provider everywhere",
		"a **Custom OpenAI-compatible API** provider must provide the compatible chat path",
		"tries `GET <base>/models` first",
		"A new custom address must answer its model-list check before it can be saved",
		"when the model-list endpoint answers 401 or 403",
		"z-ai-direct is connected · coding plan · 3 models",
		"z-ai-direct is connected · pay-as-you-go · 10 models",
		"when the plan is paused",
		"codeaf is not currently listed; a request has been\ndrafted but has not been sent.",
	} {
		if !strings.Contains(page, sentence) {
			t.Errorf("services page does not state %q", sentence)
		}
	}
}

// THE CHAT MANUAL SPEAKS THE PERSON'S WORDS AND NOT THE HARNESS'S.
//
// `auditor`, `verdict`, `verified` and `refuted` are the machinery's own
// vocabulary, and internal/session bans them from every string a person or the
// chat model reads (task_audit.go's vocabulary law, held there by
// `assertPlainWords`). The manual is read by both — the chat answers "why did it
// do that" out of these pages — so the same law holds here, and it needs a gate
// of its own because a page is written by hand and no landing passes through it.
//
// A WORD INSIDE BACKTICKS IS AN ADDRESS AND NOT A FINDING, which is the same
// carve-out the engine's own test makes for `task.audit` and `reaudit`: the role
// a spend row is filed under is called `auditor`, a person reading their bill has
// to be able to find it, and a page that renamed it would be a page whose word
// their machine does not answer to.
//
// AND IT IS THE FOUR WORDS AND NOT THE WHOLE LIST. `audit` is in `task.audit` and
// in half the sentences about it; `unverified` is what bare's own file rows are
// called. Those are addresses too, and the four here are the ones that describe
// WORK — which is what the law is about.
func TestNoChatPageSpeaksTheHarnessesOwnVocabulary(t *testing.T) {
	banned := regexp.MustCompile(`(?i)\b(auditors?|verdicts?|verified|refuted)\b`)
	// Everything inside backticks is a handle somebody types or reads back.
	handles := regexp.MustCompile("`[^`]*`")
	for _, section := range Chat().Sections() {
		scanned := handles.ReplaceAllString(section.Title+"\n"+section.Body, "")
		if found := banned.FindString(scanned); found != "" {
			t.Errorf("%s · %q says %q, which is the harness's own vocabulary and not the person's",
				section.Page, section.Title, found)
		}
	}
}

// C14: the manual's protected-name list is held against the engine's one policy
// list, so changing a branch name cannot leave the person reading stale advice.
func TestC14TheChatManualNamesEveryProtectedBranch(t *testing.T) {
	const source = "../session/task_branch_protection.go"
	parsed, err := parser.ParseFile(token.NewFileSet(), source, nil, 0)
	if err != nil {
		t.Fatalf("%s: %v", source, err)
	}
	var names []string
	for _, decl := range parsed.Decls {
		block, ok := decl.(*ast.GenDecl)
		if !ok || block.Tok != token.VAR {
			continue
		}
		for _, item := range block.Specs {
			value, ok := item.(*ast.ValueSpec)
			if !ok || len(value.Names) != 1 || value.Names[0].Name != "protectedBranchNames" || len(value.Values) != 1 {
				continue
			}
			literal, ok := value.Values[0].(*ast.CompositeLit)
			if !ok {
				t.Fatalf("%s: protectedBranchNames is not one literal list", source)
			}
			for _, element := range literal.Elts {
				word, ok := element.(*ast.BasicLit)
				if !ok || word.Kind != token.STRING {
					t.Fatalf("%s: protectedBranchNames contains a non-string entry", source)
				}
				name, err := strconv.Unquote(word.Value)
				if err != nil {
					t.Fatal(err)
				}
				names = append(names, name)
			}
		}
	}
	if len(names) == 0 {
		t.Fatalf("%s: protectedBranchNames was not found", source)
	}
	page, ok := Chat().Page("how-tasks-run")
	if !ok {
		t.Fatal("the chat manual has no how-tasks-run page")
	}
	for _, name := range names {
		if !strings.Contains(page, "`"+name+"`") {
			t.Errorf("how-tasks-run does not name protected branch %q", name)
		}
	}
}

// #334, as it stands after the thinking-turn fix: a row of the model-call log
// may be short of a figure, and the page has to say why a missing one is honest
// rather than broken. The page-level probe above is not enough to hold that:
// the whole page is about calls and costs, so it reaches models-and-cost with
// or without the explanation. This pins the explanation itself to the section a
// person asking the question is actually handed.
func TestTheCallLogPageSaysWhyAFigureIsMissingFromARow(t *testing.T) {
	const said = "there is none to price on a call with nowhere else"
	for _, section := range Chat().Search("why is cost_s missing on a call log row", DefaultResults) {
		if section.Page == "models-and-cost" && strings.Contains(section.Body, said) {
			return
		}
	}
	t.Fatalf("the question does not reach a section that says %q; a row missing a figure reads as a broken row", said)
}

// A senior-dev run on a project whose build it could not find ends with a
// sentence a person pastes back as a question, and a person with a harness of
// their own asks how to hand it over. Both reach the section that names the
// flags, and the CMake shape reaches the section that names its default.
func TestTheUndiscoveredBuildQuestionsReachTheVerifyFlags(t *testing.T) {
	for _, probe := range []struct {
		asked string
		says  string
	}{
		{"senior-dev says no build entrypoint could be discovered", "--verify-test"},
		{"how do I tell senior-dev which command runs my tests", "--verify-test"},
		{"senior-dev failed verification on my fuzz target harness", "--verify-build"},
		{"does senior-dev build a cmake project and run ctest", "cmake-build"},
	} {
		found := false
		for _, section := range Chat().Search(probe.asked, DefaultResults) {
			if section.Page == "senior-dev" && strings.Contains(section.Body, probe.says) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%q does not reach a senior-dev section that says %q", probe.asked, probe.says)
		}
	}
}

// A senior-dev run whose .senior-dev went away under it ended with a sentence a
// person pastes back as a question, and whoever starts it from a benchmark rig
// asks how to keep its store out of the folder. Both reach the section that
// names the flag, and the ending a removed store now gives reaches the section
// that explains it. Where the database lives now, and what happens when the
// work empties .senior-dev, are asked in a person's words too.
func TestTheVanishedStoreQuestionsReachTheStateDir(t *testing.T) {
	for _, probe := range []struct {
		asked string
		says  string
	}{
		{"senior-dev crashed with projection.lock no such file or directory", "--state-dir"},
		{"open .senior-dev/projection.lock: no such file or directory", "--state-dir"},
		{"keep senior-dev's session database outside the folder", "SENIOR_DEV_STATE_DIR"},
		{"what does senior-dev's --state-dir do", "--state-dir"},
		{"senior-dev says its store was removed while the run was working", "was removed while the run was working"},
		{"where does senior-dev keep its session database", "store/"},
		{"senior-dev's .senior-dev folder was deleted in the middle of a run", "written back"},
		{"make clean deleted .senior-dev while senior-dev was working", "puts back the brief"},
	} {
		found := false
		for _, section := range Chat().Search(probe.asked, DefaultResults) {
			if section.Page == "senior-dev" && strings.Contains(section.Body, probe.says) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%q does not reach a senior-dev section that says %q", probe.asked, probe.says)
		}
	}
}

// A person whose reply vanished asks in their own words, and there is exactly
// one page that can say who ended it. The pins are the two halves the fix owes
// them: that a stop of their own is the only silent door, and that a thinking
// model is not a silence at all.
func TestTheVanishedReplyQuestionsReachTheAnswer(t *testing.T) {
	for _, probe := range []struct {
		asked string
		page  string
		says  string
	}{
		{"my reply just stopped with no error and no note", "models-and-cost", "ask again to pick it up"},
		{"my answer disappeared when I opened the conversation in another window", "models-and-cost", "ask again to pick it up"},
		{"it thought for two minutes and then said nothing", "lanes", "a ceiling on a still wire"},
		{"is a model that is thinking treated as a stall", "lanes", "a ceiling on a still wire"},
		// And the half the repair owes them: after a conversation moves, the
		// question is asked again for them rather than by them.
		{"do I have to type my question again after moving a conversation here", "models-and-cost", "asks your question again by itself"},
		{"the reply stopped when this conversation moved", "models-and-cost", "asking again"},
		{"why did the answer start again on its own when I moved the conversation", "home", "asks your question again for you"},
		{"it said nobody was left watching but I was sitting right here", "models-and-cost", "still watching"},
		{"which window did it think had gone", "models-and-cost", "names the window"},
		{"the engine holding this conversation was stopped", "models-and-cost", "engine holding this conversation was stopped"},
	} {
		found := false
		for _, section := range Chat().Search(probe.asked, DefaultResults) {
			if section.Page == probe.page && strings.Contains(section.Body, probe.says) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%q does not reach a section that says %q; a reply that vanished has nowhere to be explained",
				probe.asked, probe.says)
		}
	}
}

// #161: a person asking about the bill for a cut reply must reach the receipt
// rule itself, not merely a neighbouring section about retries or stream walls.
func TestTheCutReplyCostQuestionReachesTheReceiptAnswer(t *testing.T) {
	const said = "calls the provider charged for and could not be priced"
	for _, section := range Chat().Search("was I charged for a reply that got cut off", DefaultResults) {
		if section.Page == "models-and-cost" && strings.Contains(section.Body, said) {
			return
		}
	}
	t.Fatalf("the cut-reply cost question does not reach the section that says %q", said)
}

// 2026-09-10: a task writing one large file was cut at its wall three times
// while it streamed at full speed. The wall now asks whether a reply kept pace
// before it cuts, and a person who watched a long write die, or who reads the
// cut sentence on an error row, has to reach the section that says so — not the
// silence clocks beside it.
func TestALongWriteCutAtTheWallReachesThePaceAnswer(t *testing.T) {
	for _, probe := range []struct{ asked, page, says string }{
		{"why does writing a big file keep getting cut off", "what-i-can-do", "is **not** cut for taking a long time"},
		{"the reply ran past 2m30s without finishing and was cut", "models-and-cost", "checks its speed before it cuts"},
		{"a long reply that is still writing gets cut", "models-and-cost", "checks its speed before it cuts"},
	} {
		found := false
		for _, section := range Chat().Search(probe.asked, DefaultResults) {
			if section.Page == probe.page && strings.Contains(section.Body, probe.says) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%q does not reach the %s section that says %q", probe.asked, probe.page, probe.says)
		}
	}
}

// #578: a ground never climbs out of the machine's scratch, so a workspace under
// the temporary directory runs in place instead of cutting a branch off whatever
// repository happens to sit above it. The page-level probe above cannot hold
// that on its own — how-tasks-run wins every question with the words "task" and
// "branch" in it, edit or no edit — so this pins the sentence to the section the
// person who noticed the missing branch is actually handed.
func TestTheGroundPageSaysAWorkspaceInScratchDoesNotClimbOutOfIt(t *testing.T) {
	const said = "climbs out of the machine's scratch"
	for _, section := range Chat().Search("my task under /tmp ran in place instead of getting its own branch", DefaultResults) {
		if section.Page == "how-tasks-run" && strings.Contains(section.Body, said) {
			return
		}
	}
	t.Fatalf("the question does not reach a section that says %q; somebody whose task got no branch is left with the ladder alone, which reads as though rung 3 had answered", said)
}

func TestCanYouSearchTheWebReadsTheFirecrawlLadder(t *testing.T) {
	// V6: The question a person asks retrieves the implemented zero-key ladder
	// and the exact Firecrawl failure string in one self-contained section.
	found := Chat().Search("can you search the web", DefaultResults)
	for _, section := range found {
		if section.Page != "what-i-can-do" || section.Title != "Can you search the web?" {
			continue
		}
		for _, want := range []string{
			"Firecrawl: keyless, with a free monthly allowance and no key needed",
			"DuckDuckGo remains available as an explicit pin",
			"Search failed (firecrawl): <err>",
			"5 of 12 results · firecrawl",
		} {
			if !strings.Contains(section.Body, want) {
				t.Errorf("search section does not contain %q:\n%s", want, section.Body)
			}
		}
		return
	}
	t.Fatalf("search question did not retrieve its section: %#v", found)
}

// V6 and V9: the searchable account says settings are live, names receipts,
// and contains no stale next-session promise about search.
func TestSearchManualDescribesLiveSettingsAndNamedReceipts(t *testing.T) {
	for _, test := range []struct {
		question string
		title    string
		wants    []string
	}{
		{
			question: "which search engine answered?",
			title:    "Which search engine answered?",
			wants:    []string{"5 results · firecrawl", "3 of 8 results · exa", "no results · firecrawl", "search"},
		},
		{
			question: "I set a search key and nothing changed",
			title:    "I set a search key and nothing changed",
			wants:    []string{"next search in this conversation", "Search failed (exa): no API key", "now firecrawl, keyless"},
		},
	} {
		found := Chat().Search(test.question, DefaultResults)
		var body string
		for _, section := range found {
			if section.Page == "what-i-can-do" && section.Title == test.title {
				body = section.Body
				break
			}
		}
		if body == "" {
			t.Errorf("%q did not retrieve %q: %#v", test.question, test.title, found)
			continue
		}
		for _, want := range test.wants {
			if !strings.Contains(body, want) {
				t.Errorf("%q section does not contain %q:\n%s", test.title, want, body)
			}
		}
	}

	for _, section := range Chat().Sections() {
		body := strings.ToLower(strings.Join(strings.Fields(section.Title+"\n"+section.Body), " "))
		for _, sentence := range strings.Split(body, ". ") {
			if (strings.Contains(sentence, "web_search") || strings.Contains(sentence, "search.exakey") || strings.Contains(sentence, "search.firecrawlkey")) && strings.Contains(sentence, "next session") {
				t.Errorf("search sentence in %s/%s still promises the next session: %s", section.Page, section.Title, strings.TrimSpace(sentence))
			}
		}
	}
}

// The two corpora must stay strangers. This is the package-level half of the
// same law internal/session tests from the belt side: a chat page and a
// resident page may never share a name, because a name is how a page is asked
// for by hand and one name reaching two products is a coin toss.
func TestTheTwoCorporaShareNoPageName(t *testing.T) {
	resident := map[string]bool{}
	for _, name := range Pages() {
		resident[name] = true
	}
	for _, name := range Chat().Pages() {
		if resident[name] {
			t.Errorf("page %q exists in both the resident and chat manuals", name)
		}
	}
}

// EVERY PLACE OPENS, ALWAYS — AND NO PAGE MAY SAY OTHERWISE.
//
// The three gates around this corpus check that a name is MENTIONED. None of
// them can see whether the sentence around the name is true, and that is how a
// wave which made three refusals impossible shipped with three pages still
// stating them: `tab` skipping a shut room, a place asked for by name saying why
// it will not open, and `ctrl+.` doing nothing on a machine that has run
// nothing. The pages are the only thing the model knows about this program, so
// on a fresh machine it told people that the key they had just been given did
// nothing — the exact experience the wave was built to end.
//
// This is the truth-side gate for the one claim that was retired: a place
// refusing. Each phrase below shipped in the corpus and each is now false of the
// code — nextPage walks the order table unconditionally, showPage has no refusal
// path left in it, and both doors onto the tasks place are the same door.
//
// IT IS A SHORT LIST ON PURPOSE. A gate that tried to read English would fail
// on the pages that tell the story of the retired refusal, which several
// deliberately do; these are the sentences that ASSERTED it.
func TestNoChatPageSaysAPlaceCanRefuseToOpen(t *testing.T) {
	retired := []string{
		"goes past a place that has nothing to open",
		"Two rooms can be shut",
		"still says why\nit will not open",
		"Does nothing when nothing has run",
		"A room\nthat has nothing to open says so in the conversation",
		"and open nothing.",
	}
	for _, section := range Chat().Sections() {
		for _, phrase := range retired {
			if strings.Contains(section.Body, phrase) {
				t.Errorf("%s · %q still says a place can refuse to open: %q",
					section.Page, section.Title, phrase)
			}
		}
	}
}

// THE FRESH-INSTALL QUESTIONS REACH THE SECTION THAT ANSWERS THEM, not only
// the right page: the worker question has to meet `/crew pin worker`, the
// privacy question the OpenRouter data collection policy, and
// the model-and-cost question the crew picked per task and its estimate.
func TestTheFreshInstallQuestionsReachTheirAnswers(t *testing.T) {
	for _, probe := range []struct{ asked, says string }{
		{"how do I change the model the task worker uses?", "/crew pin worker"},
		{"is my code sent anywhere that logs it?", "free routes in use (may log prompts)"},
		{"is my code sent anywhere that logs it?", "sets `data_collection` to `deny`"},
		{"does OpenRouter train on my prompts", "pick another model with /model"},
		{"which model are you using and what does a task cost?", "picked for each task"},
	} {
		found := false
		for _, section := range Chat().Search(probe.asked, DefaultResults) {
			if section.Page == "models-and-cost" && strings.Contains(section.Body, probe.says) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%q does not reach the models-and-cost section that says %q", probe.asked, probe.says)
		}
	}
}

// C12: Each troubleshooting question reaches the actual restart section,
// rather than another mention of a key elsewhere on the same page.
func TestKeyTroubleshootingReachesTheEngineRestartSection(t *testing.T) {
	for _, question := range []string{
		"I changed or unset my API key in the shell but codeaf still uses the old one",
		"your key was not accepted for this model",
		"codeaf ignores my OPENAI_API_KEY",
	} {
		found := false
		for _, section := range Chat().Search(question, DefaultResults) {
			if section.Page == "starting-codeaf" && strings.Contains(section.Title, "still uses the old one") && strings.Contains(section.Body, "codeaf engine --stop --workspace <dir>") {
				found = true
			}
		}
		if !found {
			t.Errorf("%q missed the restart section", question)
		}
	}
}

// C12, F5 and F7: The retrieved restart answer names every busy condition,
// stays self-contained, and offers copyable commands for spaces and apostrophes.
func TestEnvironmentRestartManualNamesBackgroundWorkAndQuotesCommands(t *testing.T) {
	for _, section := range Chat().Search("I changed or unset my API key in the shell but codeaf still uses the old one", DefaultResults) {
		if section.Page != "starting-codeaf" || !strings.Contains(section.Title, "still uses the old one") {
			continue
		}
		for _, needle := range []string{"no window", "no turn", "no question", "no background task, job", "or run", "next open it or switch models"} {
			if !strings.Contains(section.Body, needle) {
				t.Errorf("restart answer omits %q: %s", needle, section.Body)
			}
		}
		if len(section.Title)+len(section.Body) > 2000 || strings.Contains(section.Body, "grace") {
			t.Fatal("restart answer is too long or teaches a grace period")
		}
		for _, example := range []struct{ command, workspace string }{
			{"codeaf engine --stop --workspace '/tmp/my project'", "/tmp/my project"},
			{`codeaf engine --stop --workspace '/tmp/it'\''s project'`, "/tmp/it's project"},
		} {
			if !strings.Contains(section.Body, example.command) {
				t.Errorf("restart answer omits the quoted example %s", example.command)
				continue
			}
			out, err := exec.Command("bash", "-c", "codeaf() { printf '%s\\n' \"$@\"; }; "+example.command).Output()
			if err != nil || string(out) != "engine\n--stop\n--workspace\n"+example.workspace+"\n" {
				t.Errorf("manual command arguments = %q, error %v", out, err)
			}
		}
		return
	}
	t.Fatal("the restart answer could not be retrieved")
}

// C12 and F8: The guide's current keys answer agrees with the default and custom
// doors and explains when a changed terminal environment reaches the engine.
// The earlier captured terminal reply is historical evidence, not this answer.
func TestGuideKeysAnswerNamesBothLaddersAndTheEnvironmentRestart(t *testing.T) {
	body, err := os.ReadFile("../../docs/GUIDE.md")
	if err != nil {
		t.Fatal(err)
	}
	_, answer, ok := strings.Cut(string(body), "## Models, keys, and spending\n")
	if !ok {
		t.Fatal("guide no longer has its keys answer")
	}
	answer, _, _ = strings.Cut(answer, "<details>")
	for _, needle := range []string{
		"`OPENROUTER_API_KEY`, then\n`api_key`", "`OPENAI_API_KEY` only if it starts\nwith `sk-or-`",
		"custom `CODEAF_BASE_URL`", "`OPENROUTER_API_KEY`, `OPENAI_API_KEY` of\nany shape, then the profile key",
		"engine restarts", "no window, turn, question or background work", "names its stop command",
	} {
		if !strings.Contains(answer, needle) {
			t.Errorf("guide keys answer omits %q", needle)
		}
	}
}

// The realnative rerun exposed four answers that were materially wrong or could
// not be found. These probes assert that each question reaches the section that
// now carries the correction, and that the section distinguishes the right
// answer from the wrong one rather than merely sharing a topic.
func TestTheRerunQuestionsReachTheirCorrectedSections(t *testing.T) {
	asked := []struct {
		question string
		page     string
		title    string
		says     []string
	}{
		{
			// q2: a judge is a model. Since automations replaced standing orders a
			// watch whose provider went away does not go quiet: every look ends
			// `couldn't check` with the reason, what it had seen is untouched, and
			// the next look on its rhythm is the retry — so connecting the provider
			// again is the whole of the way back.
			question: "my codeaf background watch stopped after disconnecting OpenRouter what happens and how do I restore it",
			page:     "automations",
			title:    "Will a watch retry if my API key is missing or the provider is disconnected",
			says: []string{"it ends `couldn't check` with the reason", "it changes\nnothing about what the watch has seen",
				"The next look on its rhythm simply tries again", "connecting the provider again (`/connect`)"},
		},
		{
			// q5: a task's workers, an automation's run and a team's members all
			// read the same memory section a conversation there carries.
			question: "do saved memories and restrictions reach team managers, team members, and tasks",
			page:     "what-i-remember",
			title:    "Does a task, an automation or a team member see my memory?",
			says:     []string{"every worker's brief closes on the conversation's memory section", "read-only", "team's manager and members"},
		},
		{
			// q5: the member page carries the same memory at the start door: the
			// whole block from the first request, nothing fetched later.
			question: "when a manager starts a member do the workspace's saved rules apply before its first request",
			page:     "team-manager",
			title:    "When a manager starts a member",
			says:     []string{"in front of its first request", "Nothing is fetched later or picked per message", "fit is refused when it is kept rather than dropped later"},
		},
		{
			// q4: the forgetting section, reached by the words a person actually
			// uses, and answering that a search is reading only.
			question: "search old conversations re-activate saved context decision memory",
			page:     "what-i-remember",
			title:    "Can a forgotten memory come back or be relearned",
			says:     []string{"Searching an old conversation does not\nbring a forgotten line back", "search is reading, not\nremembering"},
		},
		{
			// q1: nothing runs while the machine is off or every window is closed —
			// there is no operating-system timer to ask any more — and what fell
			// due catches up ONCE when a window is next open, marked late, rather
			// than once per slot it missed.
			question: "what happens to a check missed while my computer was off",
			page:     "automations",
			title:    "Does it run in the background when codeaf is closed",
			says:     []string{"runs once", "marked `late`", "next slot is the first after now", "Nothing is installed on the"},
		},
	}
	for _, ask := range asked {
		reached := false
		for _, section := range Chat().Search(ask.question, DefaultResults) {
			if section.Page != ask.page || !strings.Contains(section.Title, ask.title) {
				continue
			}
			reached = true
			for _, needle := range ask.says {
				if !strings.Contains(section.Body, needle) {
					t.Errorf("%q reached %q but its body omits %q", ask.question, section.Title, needle)
				}
			}
		}
		if !reached {
			found := Chat().Search(ask.question, DefaultResults)
			where := make([]string, 0, len(found))
			for _, section := range found {
				where = append(where, section.Page+" \u00b7 "+section.Title)
			}
			t.Errorf("%q does not reach %s \u00b7 %q; it reached %v", ask.question, ask.page, ask.title, where)
		}
	}
}

// The question of whether a remembered failure stops codeaf trying a tool again
// is still asked, and the answer moved: failed attempts are no longer kept at all
// (the prior-outcome advisory was removed with the rest of the memory nobody
// could see), so the honest answer is "no, nothing bans a tool", and the one
// trace of a failure is the bash fix hint. This probe reaches that section by
// the actual question and a natural paraphrase, and asserts that content.
func TestAFailedMethodQuestionReachesTheObservedOutcomeAdvisory(t *testing.T) {
	asks := []string{
		"Does codeaf remembering a failed method mean it will never try that tool again? What if inputs change?",
		"will codeaf avoid retrying a tool that failed before if my inputs have changed",
	}
	const title = "Remembering a failed method or tool"
	says := []string{
		"codeaf does not remember which methods or tools failed",
		"nothing it keeps\nbans a tool or a command",
		"When the inputs have changed, the agent\nsimply runs, reads or adapts",
		"never stops a command running",
	}
	for _, question := range asks {
		reached := false
		for _, section := range Chat().Search(question, DefaultResults) {
			if section.Page != "what-i-remember" || !strings.Contains(section.Title, title) {
				continue
			}
			reached = true
			for _, needle := range says {
				if !strings.Contains(section.Body, needle) {
					t.Errorf("%q reached %q but its body omits %q", question, section.Title, needle)
				}
			}
		}
		if !reached {
			found := Chat().Search(question, DefaultResults)
			where := make([]string, 0, len(found))
			for _, section := range found {
				where = append(where, section.Page+" \u00b7 "+section.Title)
			}
			t.Errorf("%q does not reach what-i-remember \u00b7 %q; it reached %v", question, title, where)
		}
	}
}

// Asked what happens to last week's failure when the data file has changed, the
// answer is now that no failure is carried forward at all: the agent reads the
// changed file and runs what it needs, and the only trace is the fix hint, which
// appears only for the same error text. This probe reaches the dedicated section
// by the asker's actual words and asserts that content.
func TestChangedInputQuestionReachesRetainedHistory(t *testing.T) {
	const question = "If a command failed last week but the data file has changed, how will codeaf use that experience now?"
	const title = "What happens to old command results when input files change?"
	says := []string{
		"A command that failed before is\nnot remembered as a failure",
		"the\nagent reads the file and runs what it needs now",
		"only if the same error text comes back",
	}
	reached := false
	for _, section := range Chat().Search(question, DefaultResults) {
		if section.Page != "what-i-remember" || !strings.Contains(section.Title, title) {
			continue
		}
		reached = true
		for _, needle := range says {
			if !strings.Contains(section.Body, needle) {
				t.Errorf("%q reached %q but its body omits %q", question, section.Title, needle)
			}
		}
	}
	if !reached {
		found := Chat().Search(question, DefaultResults)
		where := make([]string, 0, len(found))
		for _, section := range found {
			where = append(where, section.Page+" · "+section.Title)
		}
		t.Errorf("%q does not reach what-i-remember · %q; it reached %v", question, title, where)
	}
}

// codeaf app connects every provider the terminal does; a person asking
// how reaches the section that says so, and not an older line that denied it.
func TestAppProviderQuestionsReachTheirSection(t *testing.T) {
	const heading = "Connecting a provider from the app"
	for _, asked := range []string{
		"can the app connect ollama",
		"connect a custom endpoint in the app",
		"sign in with chatgpt in the app",
		"app z.ai region",
	} {
		var reached bool
		for _, section := range Chat().Search(asked, DefaultResults) {
			if section.Page == "running-from-the-terminal" && strings.HasPrefix(section.Title, heading) {
				reached = true
				break
			}
		}
		if !reached {
			t.Errorf("%q does not reach %q", asked, heading)
		}
	}
}

// /helpers: the questions a person in the middle of some work asks when they
// want it to become a team, and the ones they ask about saying no, reach the
// sections that answer them by name, not just the pages they are on.
func TestHelpersQuestionsReachTheirSections(t *testing.T) {
	for _, probe := range []struct{ question, page, title string }{
		{"how do I turn this conversation into a team", "team-manager", "Turn this conversation into a team"},
		{"convert this chat to a team with it as the manager", "team-manager", "Turn this conversation into a team"},
		{"bring in helpers for what I am working on", "team-manager", "Turn this conversation into a team"},
		{"what does /helpers send to the model", "team-manager", "Turn this conversation into a team"},
		{"what does + New from this session in the Teams dropdown do", "conversations-and-teams", "the Teams dropdown and + New from this session"},
		{"why is + New from this session missing when a team is selected", "conversations-and-teams", "the Teams dropdown and + New from this session"},
		{"why does /helpers say this conversation has no team", "team-manager", "When + New from this session or /helpers says no"},
		{"/helpers says open that conversation first", "team-manager", "When + New from this session or /helpers says no"},
		{"what does /helpers do in a manager", "team-manager", "Turn this conversation into a team"},
		{"how is the team from + New from this session named", "team-manager", "How a team made from a conversation is named"},
		{"why did my new team's name change", "team-manager", "How a team made from a conversation is named"},
		{"why did the chat suggest bringing in helpers", "team-manager", "Why the chat suggested bringing in helpers"},
		{"the model asked if I want a small team working in parallel", "team-manager", "Why the chat suggested bringing in helpers"},
		{"I said no to the helpers, how do I cancel the team", "team-manager", "Cancel a team nobody joined"},
		{"what does team_dissolve do", "team-manager", "Cancel a team nobody joined"},
	} {
		found := Chat().Search(probe.question, DefaultResults)
		reached := false
		where := make([]string, 0, len(found))
		for _, section := range found {
			where = append(where, section.Page+" · "+section.Title)
			if section.Page == probe.page && strings.Contains(section.Title, probe.title) {
				reached = true
			}
		}
		if !reached {
			t.Errorf("%q does not reach %s · %q; it reached %v", probe.question, probe.page, probe.title, where)
		}
	}
}

// A person asking why an issue shows no size must reach the factory's size
// section, and not the context-window or debug-record pages that also say
// "size". The section is the one place that says a size has three sources
// and that an issue's length is not one of them.
func TestFactoryNoSizeQuestionsReachTheHowBigIsAJobSection(t *testing.T) {
	const heading = "how big is a job"
	for _, asked := range []string{
		"why does my issue have no size",
		"how big is a job",
		"factory size: filter shows no size for my issue",
		"why does the factory say no size label",
	} {
		sections := Chat().Search(asked, DefaultResults)
		var reached bool
		for _, section := range sections {
			if section.Page == "factory" && strings.HasPrefix(section.Title, heading) {
				reached = true
				break
			}
		}
		if !reached {
			t.Errorf("%q does not reach the factory section %q", asked, heading)
			continue
		}
		if first := sections[0]; first.Page != "factory" || !strings.HasPrefix(first.Title, heading) {
			t.Errorf("%q reaches %q but %s · %q ranks above it", asked, heading, first.Page, first.Title)
		}
	}
}

// Contract P4: The questions reach the section that explains the fallback
// and quotes the job record lines.
func TestFactoryIssuePipelineQuestionsReachTheFallbackSection(t *testing.T) {
	for _, asked := range []string{
		"my factory.yaml pipeline is ignored",
		"jobs run the built-in steps instead of my pipeline",
		"what is the issues key in factory.yaml",
	} {
		found := false
		for _, section := range Chat().Search(asked, DefaultResults) {
			if section.Page != "factory" || !strings.HasPrefix(section.Title, "my factory.yaml pipeline is ignored") {
				continue
			}
			found = true
			for _, want := range []string{
				"pipeline:\n  issue: [plan, write]",
				"`issues:`", "`size.issue`", "`model`", "`label`", "library",
				"This repository has no .codeaf/factory.yaml on its main branch, so this job runs the built-in steps.",
				".codeaf/factory.yaml has no pipeline: issue: list, so this job runs the built-in steps.",
			} {
				if !strings.Contains(section.Body, want) {
					t.Errorf("section reached by %q is missing %q", asked, want)
				}
			}
			break
		}
		if !found {
			t.Errorf("%q does not reach the issue pipeline fallback section", asked)
		}
	}
}

func TestFactoryRecipeHeldWriteQuestionReachesFactory(t *testing.T) {
	for _, asked := range []string{"factory_recipe bank it refused held folder", "factory recipe cannot write while a program holds the folder"} {
		found := false
		for _, section := range Chat().Search(asked, DefaultResults) {
			if section.Page == "factory" && strings.HasPrefix(section.Title, "from chat to the factory") {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%q does not reach the factory recipe write instructions", asked)
		}
	}
}

// A person whose `factory_item` card sat on the screen, or never appeared, must
// reach the section that says how it is answered and what it does not do.
func TestFactoryItemCardAnswerQuestionsReachTheAnswerSection(t *testing.T) {
	for _, asked := range []string{
		"how do I answer the factory_item card in the terminal",
		"factory_item stuck running and the card never appeared",
		"how do I say yes or keep it on the factory item card",
		"does typing a sentence on the factory item card change the item",
	} {
		found := false
		for _, section := range Chat().Search(asked, DefaultResults) {
			if section.Page == "factory" && strings.HasPrefix(section.Title, "answer the factory_item card") {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%q does not reach the factory_item card answer section", asked)
		}
	}
}

// A person asking how to merge, or why a factory job will not merge, must
// reach the section that names Merge, its one check and auto-merge; the
// pages about merging a task's branch also say "merge".
func TestFactoryMergeQuestionsReachTheMergeSection(t *testing.T) {
	const heading = "merge a job's pull request"
	for _, asked := range []string{
		"how do I merge the factory job's pull request",
		"why won't the factory merge my pull request",
		"factory auto-merge",
		"can the factory merge automatically when checks pass",
	} {
		found := false
		for _, section := range Chat().Search(asked, DefaultResults) {
			if section.Page == "factory" && strings.HasPrefix(section.Title, heading) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%q does not reach the factory section %q", asked, heading)
		}
	}
}

// A rule beyond the section cap is absent from the answer a model actually reads,
// even when searching finds the correct page. Stopped-result handling therefore
// needs its own searchable section and both halves of the rule in the context.
func TestTheChatManualExplainsStoppedResultRouting(t *testing.T) {
	text := strings.Join(strings.Fields(Chat().Context("can a stopped task's result start the same request again", DefaultResults)), " ")
	for _, want := range []string{
		"answering that result does not start the same request again",
		"A new instruction you type is a fresh request and can be judged normally",
		"every result is known to be stopped for the current request",
		"no fresh human message was consumed",
		"Recovery notices without result provenance follow normal routing",
		"These cases have no extra protection against restarting stopped work",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the retrieved stopped-result answer omits %q", want)
		}
	}
}

func TestTheCellReportQuestionsReachTheAnswer(t *testing.T) {
	for _, probe := range []struct{ asked, says string }{
		{"how much data did syncing this conversation upload", "codeaf cell report [<cell>]"},
		{"how do I see the bytes and requests a sync used", "one row per flush"},
		{"does codeaf send my sync usage numbers anywhere", "Nothing is exported unless you"},
		{"can I export the sync cost report to a file", "codeaf cell report --export <file>"},
		{"do the sync stats contain my file names or titles", "no file names, no titles and no content"},
	} {
		found := false
		for _, section := range Chat().Search(probe.asked, DefaultResults) {
			if section.Page == "running-from-the-terminal" && strings.Contains(section.Body, probe.says) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%q does not reach a running-from-the-terminal section that says %q", probe.asked, probe.says)
		}
	}
}

func TestTheMovedChatQuestionsReachTheAnswer(t *testing.T) {
	for _, probe := range []struct{ asked, says string }{
		{"set this machine up", "Set this machine up like <device> had it?"},
		{"why is node_modules missing after I continued the chat here", "`node_modules` (with a `package-lock.json`"},
		{"my dev server is not running after I moved", "`was running there:` the commands"},
		{"does set up run npm ci without asking again", "consent for exactly the commands the card lists"},
		{"how do I open the copy my unsaved edits were kept as", "`k kept turns`"},
		{"there is a 1 copy note on my chat and no row to open or discard the kept turns", "press `→` on the chat's row and then `k`"},
	} {
		found := false
		for _, section := range Chat().Search(probe.asked, DefaultResults) {
			if section.Page == "home" && strings.Contains(section.Body, probe.says) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%q does not reach a home section that says %q", probe.asked, probe.says)
		}
	}
}

func TestTheSupersededChatQuestionsReachTheAnswer(t *testing.T) {
	for _, probe := range []struct{ asked, says string }{
		{"another machine continued my chat and this window only shows it", "this window now only shows it"},
		{"why did my tool call not run after I continued the chat on my laptop", "a tool call the model tries here answers with that same line"},
		{"what happens to the turns I had not synced when another computer took over the conversation", "`<K> turns from <device>: discard`"},
		{"does closing the chat let another machine take it over", "lets go of it"},
		{"sync says my computer's clock is off", "clock is off by more than 5 minutes"},
	} {
		found := false
		for _, section := range Chat().Search(probe.asked, DefaultResults) {
			if section.Page == "running-from-the-terminal" && strings.Contains(section.Body, probe.says) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%q does not reach a running-from-the-terminal section that says %q", probe.asked, probe.says)
		}
	}
}

// F8 keeps the shipped sharing explanation searchable and accurate.
func TestTheDeviceQuestionsReachTheirPages(t *testing.T) {
	const add, cont, naming = "add-or-remove-a-computer", "continuing-a-chat-on-another-computer", "naming-a-device"
	for _, probe := range []struct{ asked, page, says string }{
		{"why can't I type in this chat", cont, "Your words stay in the box"},
		{"my message did not send and home opened with a question", cont, "Move this chat here?"},
		{"continue on this machine", cont, "Move tower's latest chat here?"},
		{"what does running on tower mean", cont, "Move here"},
		{"what does moved from tower in 3.2s mean", cont, "Everything as you left it."},
		{"what is the card that says set this machine up", cont, "set up"},
		{"what does the hollow dot next to a device mean", add, "(offline)"},
		{"how do I add another computer", add, "On the new device, install and run: codeaf pair"},
		{"how do I add another machine", add, "alt+d how"},
		{"can I paste the link here on home", add, "paste it anywhere on home"},
		{"what does codeaf pair approve do", add, "codeaf pair approve <link-or-token>"},
		{"what is the check number on the new device", add, "Check number 4821. Approve only if"},
		{"what does codeaf pair --code do", add, "codeaf pair --code"},
		{"how do I remove a computer", add, "r remove"},
		{"can I remove a device from settings", add, "between `Connections` and `Privacy`"},
		{"where are my computers in the settings page", add, "between `Connections` and `Privacy`"},
		{"how do I revoke a computer in settings", add, "between `Connections` and `Privacy`"},
		{"add another device from settings", add, "`enter add` on `Add another device` leaves `/settings`"},
		{"what does the dot next to a computer mean", add, "○ desk (offline)"},
		{"I was told this computer was removed", add, "this device was removed by another of your devices"},
		{"how do I rename this computer", naming, "codeaf devices rename \"atlas\""},
		{"why does it show my hostname", naming, "Because you never named this device"},
		{"how do I change what my device is called", naming, "press `n`"},
		{"can I name a device when I join", naming, "codeaf pair --name"},
	} {
		found := false
		for _, section := range Chat().Search(probe.asked, DefaultResults) {
			if section.Page == probe.page && strings.Contains(section.Body, probe.says) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%q does not reach a %s section that says %q", probe.asked, probe.page, probe.says)
		}
	}
}

// C6 and C9 keep the sharing answer consistent with the default and local off switch.
// F8 keeps the shipped sharing explanation searchable and accurate.
func TestTheTeamSharingQuestionExplainsTheLocalDefaultOn(t *testing.T) {
	for _, section := range Chat().Search("do my teams show on my other computer?", DefaultResults) {
		if section.Page != "conversations-and-teams" {
			continue
		}
		complete := true
		for _, fact := range []string{
			"Settings → General → share teams", "on by default",
			"Turning it off on either computer stops sharing", "teams, members",
			"team settings", "recent Traffic as read-only history",
		} {
			complete = complete && strings.Contains(section.Body, fact)
		}
		if complete {
			return
		}
	}
	t.Fatal("the team sharing question must reach one section explaining the local default-on choice and what it shares")
}

// C30.5 replaces the old chat-only memory promise with independent encrypted sync.
// C6 and C9 keep cross-computer answers consistent with default-on team sharing.
// F8 keeps the shipped sharing explanation searchable and accurate.
func TestTheCrossComputerQuestionsReachTheFactThatAnswersThem(t *testing.T) {
	for _, probe := range []struct{ asked, page, says string }{
		{"do my teams show on my other computer?", "conversations-and-teams", "within a few seconds"},
		{"how do I turn on team sharing", "conversations-and-teams", "on by default"},
		{"how do I turn on team sharing", "conversations-and-teams", "Settings → General → share teams"},
		{"stop sharing teams with my other computer", "conversations-and-teams", "Turning it off on either computer stops sharing"},
		{"will deleting a team on my laptop delete it on my desktop?", "conversations-and-teams", "a deleted team stays deleted"},
		{"does Traffic sync between computers?", "conversations-and-teams", "32 lines per team"},
		{"do my crew settings follow me to my other computer?", "models-and-cost", "provider route and providers you turned off stay on each computer"},
		{"is my code sent anywhere before I pair", "use-this-on-another-computer", "no device record reaches the relay"},
		{"what does sync is waiting until another machine is added mean", "use-this-on-another-computer", "That is not a fault."},
		{"how do I pair a server with no browser", "add-or-remove-a-computer", "the bare token `<code>.<key>`"},
		{"the pairing link says it ran out before anyone approved it", "add-or-remove-a-computer", "a link is good for 10 minutes"},
		{"how many pairing links can I make in an hour", "add-or-remove-a-computer", "at most 10 new links in an hour and 3 waiting at once"},
		{"what happens to node_modules when I move a chat", "home", "`node_modules` (with a `package-lock.json`"},
		{"are my job logs moved with the chat", "home", "`logs/jobs/<n>.log`"},
		{"does my spend move with a chat to another computer", "home", "read again from its sealed record"},
		{"does my task branch come with me", "home", "the branch it kept is put back in your project on this machine at the same commit"},
		{"can I read the job log on my other computer", "continuing-a-chat-on-another-computer", "A single such file over 1 MiB stays behind"},
		{"is there a size limit on task journals when I move a chat", "continuing-a-chat-on-another-computer", "A task journal has no size limit and always moves whole."},
		{"is the task history carried to the other computer", "continuing-a-chat-on-another-computer", "rebuilt from the chat's own record"},
		{"does /remember work on my other computer", "what-i-remember", "within one sync round"},
		{"how do I take a chat back from my other computer", "continuing-a-chat-on-another-computer", "Nothing has to be returned or switched off first."},
		{"what happens if two computers continue the same chat at once", "continuing-a-chat-on-another-computer", "The slower one sees `another device moved this chat first`"},
		{"where does sync go by default", "relay-hosted-or-your-own", "https://codeaf.agentfield.ai/fabric"},
		{"which relay does a dev build or staging build use", "relay-hosted-or-your-own", "https://caf-fabric-dev.instrument-santosh.workers.dev"},
		{"do dev and stable builds sync with each other", "relay-hosted-or-your-own", "Channels do not sync with each other"},
		{"sync off and my chats are gone", "home", "Home still lists every chat on this computer"},
	} {
		found := false
		for _, section := range Chat().Search(probe.asked, DefaultResults) {
			if section.Page == probe.page && strings.Contains(section.Body, probe.says) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%q does not reach a %s section that says %q", probe.asked, probe.page, probe.says)
		}
	}
}

// These are the four original capability questions from #1378 and #1937.
func TestSkillCapabilityQuestionsReachTheirAnswer(t *testing.T) {
	for _, row := range []struct {
		question, page, heading string
		facts                   []string
	}{
		{"what is a skill", "skills-from-other-tools", "What is a skill", []string{"SKILL.md", "/skill"}},
		{"can you use skills", "skills-from-other-tools", "Can you use skills", []string{"Yes", "SKILL.md", "/skill"}},
		{"do you have skills", "skills-from-other-tools", "Can you use skills", []string{"Yes", "SKILL.md", "/skill"}},
		{"why can't you use my skills", "use-skill", "Why can't you use my skills", []string{"memory.enabled", "SKILL.md", "/skill"}},
	} {
		t.Run(row.question, func(t *testing.T) {
			found := Chat().Search(row.question, DefaultResults)
			for index, section := range found {
				if section.Page != row.page || !strings.HasPrefix(section.Title, row.heading) {
					continue
				}
				if row.question == "what is a skill" && index != 0 {
					t.Errorf("the definition is answer %d, want the first answer", index+1)
				}
				for _, fact := range row.facts {
					if !strings.Contains(section.Body, fact) {
						t.Errorf("answer does not explain %q", fact)
					}
				}
				return
			}
			t.Fatalf("question did not reach its %q answer in %d results", row.heading, DefaultResults)
		})
	}
}

// N4 pins all shared refusals quoted by the Windows manual sections.
func TestWindowsManualQuotesTheShellRefusal(t *testing.T) {
	page, ok := Chat().Page("running-commands-on-windows")
	if !ok {
		t.Fatal("the Windows shell page is missing")
	}
	for _, refusal := range []string{shell.NoBash, fmt.Sprintf(shell.MissingBash, "<path>"), fmt.Sprintf(shell.WSLBash, "<path>")} {
		if !strings.Contains(page, "\""+refusal+"\"") {
			t.Errorf("Windows manual must quote the shared refusal exactly: %q", refusal)
		}
	}
}

// TestSyncOffManualQuotesExactSentences pins the retrieval probe and exact
// person-facing sentences for #2072 (sync off keeps every chat).
func TestSyncOffManualQuotesExactSentences(t *testing.T) {
	for _, probe := range []struct {
		asked   string
		page    string
		heading string
		quotes  []string
	}{
		{
			asked:   "sync off and my chats are gone",
			page:    "home",
			heading: "Sync off and my chats are gone",
			quotes: []string{
				"CODEAF_SYNC_URL=off",
				"chats from older versions alike",
				"each once, and each opens and can be written",
			},
		},
	} {
		t.Run(probe.asked, func(t *testing.T) {
			results := Chat().Search(probe.asked, DefaultResults)
			for _, section := range results {
				if section.Page != probe.page || !strings.HasPrefix(section.Title, probe.heading) {
					continue
				}
				for _, quote := range probe.quotes {
					if !strings.Contains(section.Body, quote) {
						t.Errorf("section %q on %s missing exact quote %q", section.Title, section.Page, quote)
					}
				}
				return
			}
			t.Fatalf("%q did not retrieve %q on %s within %d results", probe.asked, probe.heading, probe.page, DefaultResults)
		})
	}
}

func TestFactoryBriefLaterRequestsReachInputs(t *testing.T) {
	const heading = "Job Brief inputs"
	for _, asked := range []string{"job brief later requests answers saved notes", "job brief inputs later requests"} {
		sections := Chat().Search(asked, DefaultResults)
		found := false
		for _, section := range sections {
			if section.Page == "factory" && strings.HasPrefix(section.Title, heading) {
				found = true
			}
		}
		if !found {
			t.Errorf("%q does not reach %q", asked, heading)
		}
	}
}

// R1/R9 and F8 keep first-merge safety, local cap scope and replacement recovery reachable by ordinary questions.
func TestChatTeamSharingSafetyAnswers(t *testing.T) {
	for _, tc := range []struct {
		query string
		facts []string
	}{
		{"first team sharing backup duplicate names global managers", []string{"teams.before-sharing.json", "both appear", "Rename one in its Settings", "older global team stays global", "former-manager history", "Teams"}},
		{"shared team spending cap both computers", []string{"spending on each computer separately", "other computer is metered there"}},
		{"pairing with replace what happens to teams", []string{"teams are set aside", "Provider keys saved on this computer stay here", "This computer's teams were set aside to <path>."}},
		{"stop sharing teams with my other computer", []string{"stops sending and receiving", "encrypted copies in the vault", "history from the other computer is hidden"}},
	} {
		t.Run(tc.query, func(t *testing.T) {
			for _, section := range Chat().Search(tc.query, DefaultResults) {
				text := strings.ToLower(strings.Join(strings.Fields(section.Body), " "))
				complete := true
				for _, fact := range tc.facts {
					complete = complete && strings.Contains(text, strings.ToLower(fact))
				}
				if complete {
					return
				}
			}
			t.Fatalf("no self-contained answer to %q includes %v", tc.query, tc.facts)
		})
	}
}

func TestStorageOptInManualQuestions(t *testing.T) {
	for _, question := range []string{
		"how do I turn on sync storage",
		"why don't my chats sync to my other computer",
		"request access to sync storage",
		"does the relay store my chats",
	} {
		found := false
		for _, section := range Chat().Search(question, DefaultResults) {
			if section.Page == "relay-what-it-stores-and-sees" && strings.Contains(section.Body, "off by default") {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%q did not reach the hosted storage approval answer", question)
		}
	}
}

func TestStorageOptInSettingsAndTeamsQuestions(t *testing.T) {
	for _, probe := range []struct{ question, page, heading string }{
		{"Settings General share teams between paired computers", "settings", "General —"},
		{"Team sharing and Traffic on another computer", "team-manager", "Team sharing and Traffic"},
		{"Shared team spending caps and continued members", "team-manager", "Shared team spending caps"},
	} {
		t.Run(probe.question, func(t *testing.T) {
			for _, section := range Chat().Search(probe.question, DefaultResults) {
				if section.Page == probe.page && strings.HasPrefix(section.Title, probe.heading) {
					if !strings.Contains(section.Body, "relay storage approval") {
						t.Fatalf("approval missing: %s", section.Body)
					}
					return
				}
			}
			t.Fatalf("%q did not reach %s / %s", probe.question, probe.page, probe.heading)
		})
	}
}

func TestKnowledgeSpendingAndAutomaticCaptureManual(t *testing.T) {
	for page, phrases := range map[string][]string{
		"settings":        {"capture automatically", "existing eligible history waits", "paid model work recorded in Spend", "/budget day"},
		"models-and-cost": {"background knowledge compilation", "task summaries", "daily limit reached", "summary keeps its last reading"},
		"places":          {"Each\npaid call appears in Spend", "Knowledge build paused: daily limit reached", "retained-progress and automatic-retry"},
		"automations":     {"no new paid check starts once it is reached"},
	} {
		text, ok := Chat().Page(page)
		if !ok {
			t.Fatalf("missing page %s", page)
		}
		for _, phrase := range phrases {
			if !strings.Contains(text, phrase) {
				t.Errorf("%s does not explain %q", page, phrase)
			}
		}
	}
	for _, query := range []string{"knowledge compilation Spend daily limit", "new profile knowledge capture automatically"} {
		found := false
		for _, section := range Chat().Search(query, DefaultResults) {
			if section.Page == "settings" || section.Page == "models-and-cost" {
				found = true
			}
		}
		if !found {
			t.Errorf("knowledge question missed its settings/cost answer: %q", query)
		}
	}
}
