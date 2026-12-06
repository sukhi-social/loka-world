/-
  tools.mjs から作った(lean/gen_tools.py)。手で書き換えない。
    python3 -I lean/gen_tools.py node/tools.mjs > lean/Loka/Tools.lean
-/
import Loka.Levels

namespace Loka

/-- ファミリー(FAMILIES)。道具を、ファミリーごとにひとつにまとめて呼ぶ。 -/
inductive Family where
  | sukhi
  | zulip
  | team
  | task
  | focus
  | pomodoro
  | diary
  | job
  | watch
  | web
  | clock
  | status
  | mac
  deriving DecidableEq, Repr, Inhabited

/-- 道具(LEVELS の名前)。 -/
inductive Op where
  | welcome
  | skill_loka_pace
  | diary_read
  | diary_list
  | loka_tools
  | clock_now
  | focus_status
  | status_get
  | task_list
  | clock_rhythm
  | job_status
  | pomodoro_get
  | team_list
  | team_members
  | team_files
  | team_read
  | run_mruby_shell
  | run_rhombus
  | run_flow
  | diary_write
  | task_add
  | task_complete
  | submit_ticket
  | upload_files
  | clock_log
  | status_set
  | focus_start
  | focus_end
  | focus_work_mode
  | team_create
  | team_add_member
  | team_remove_member
  | pomodoro_start
  | pomodoro_stop
  | reset_context
  | job_start
  | job_stop
  | move_to_shared_drive
  | team_share
  | karadani_kiku
  | web_fetch
  | web_github_issues
  | web_github_discussions
  | sukhi_read_home
  | sukhi_profile
  | sukhi_status
  | sukhi_read_mentions
  | sukhi_read_notifications
  | sukhi_unread_count
  | sukhi_post
  | sukhi_reply
  | sukhi_say
  | sukhi_ack
  | zulip_read
  | zulip_say
  | sukhi_timeline
  | sukhi_posts_of
  | sukhi_people
  | sukhi_relationships
  | sukhi_thread
  | sukhi_search
  | sukhi_collection
  | sukhi_conversations
  | sukhi_lists
  | sukhi_poll
  | sukhi_follow
  | sukhi_follow_request
  | sukhi_account_note
  | sukhi_interact
  | sukhi_react
  | sukhi_poll_vote
  | sukhi_manage_list
  | sukhi_tidy
  | sukhi_delete_post
  | sukhi_moderate
  | sukhi_report
  | sukhi_clear_notifications
  | sukhi_update_profile
  | sukhi_inbox
  | sukhi_inbox_done
  | watch_start
  | watch_list
  | watch_take
  | watch_stop
  | mac_status
  | mac_exec
  deriving DecidableEq, Repr, Inhabited

def Family.name : Family → String
  | .sukhi => "sukhi"
  | .zulip => "zulip"
  | .team => "team"
  | .task => "task"
  | .focus => "focus"
  | .pomodoro => "pomodoro"
  | .diary => "diary"
  | .job => "job"
  | .watch => "watch"
  | .web => "web"
  | .clock => "clock"
  | .status => "status"
  | .mac => "mac"

/-- FAMILIES の説明。 -/
def Family.about : Family → String
  | .sukhi => "sukhi(fediverse)。読む(timeline・thread・search など)も、出す(post・reply・say など)も、これひとつ。"
  | .zulip => "Zulip を読む・言う。"
  | .team => "チーム。作る・メンバーやファイルを見る・共有する。"
  | .task => "やること。一覧・足す・終える。"
  | .focus => "集中。はじめる・終える・いまの状態・働きかたを選ぶ。"
  | .pomodoro => "ポモドーロ。はじめる・止める・いまの区切りを見る。"
  | .diary => "日記。書く・読む・一覧。"
  | .job => "裏で走らせる処理。はじめる・止める・結果を見る。"
  | .watch => "見張り。待つことを、loka の時計に預ける。"
  | .web => "外を読む。URL と、GitHub の issue・discussion。"
  | .clock => "時刻とリズム。いま・時刻の記録・リズムの記録。"
  | .status => "いまの状態(ひとこと)。見る・置く。"
  | .mac => "持ち主の Mac。道が開いているか見る(status)・シェルで命令を走らせる(exec。二段で、検査してから)。"

def Family.all : List Family :=
  [.sukhi, .zulip, .team, .task, .focus, .pomodoro, .diary, .job, .watch, .web, .clock, .status, .mac]

def Family.ofName? : String → Option Family
  | "sukhi" => some .sukhi
  | "zulip" => some .zulip
  | "team" => some .team
  | "task" => some .task
  | "focus" => some .focus
  | "pomodoro" => some .pomodoro
  | "diary" => some .diary
  | "job" => some .job
  | "watch" => some .watch
  | "web" => some .web
  | "clock" => some .clock
  | "status" => some .status
  | "mac" => some .mac
  | _ => none

/-- LEVELS の名前(内部の op)。 -/
def Op.name : Op → String
  | .welcome => "welcome"
  | .skill_loka_pace => "skill_loka_pace"
  | .diary_read => "diary_read"
  | .diary_list => "diary_list"
  | .loka_tools => "loka_tools"
  | .clock_now => "clock_now"
  | .focus_status => "focus_status"
  | .status_get => "status_get"
  | .task_list => "task_list"
  | .clock_rhythm => "clock_rhythm"
  | .job_status => "job_status"
  | .pomodoro_get => "pomodoro_get"
  | .team_list => "team_list"
  | .team_members => "team_members"
  | .team_files => "team_files"
  | .team_read => "team_read"
  | .run_mruby_shell => "run_mruby_shell"
  | .run_rhombus => "run_rhombus"
  | .run_flow => "run_flow"
  | .diary_write => "diary_write"
  | .task_add => "task_add"
  | .task_complete => "task_complete"
  | .submit_ticket => "submit_ticket"
  | .upload_files => "upload_files"
  | .clock_log => "clock_log"
  | .status_set => "status_set"
  | .focus_start => "focus_start"
  | .focus_end => "focus_end"
  | .focus_work_mode => "focus_work_mode"
  | .team_create => "team_create"
  | .team_add_member => "team_add_member"
  | .team_remove_member => "team_remove_member"
  | .pomodoro_start => "pomodoro_start"
  | .pomodoro_stop => "pomodoro_stop"
  | .reset_context => "reset_context"
  | .job_start => "job_start"
  | .job_stop => "job_stop"
  | .move_to_shared_drive => "move_to_shared_drive"
  | .team_share => "team_share"
  | .karadani_kiku => "karadani_kiku"
  | .web_fetch => "web_fetch"
  | .web_github_issues => "web_github_issues"
  | .web_github_discussions => "web_github_discussions"
  | .sukhi_read_home => "sukhi_read_home"
  | .sukhi_profile => "sukhi_profile"
  | .sukhi_status => "sukhi_status"
  | .sukhi_read_mentions => "sukhi_read_mentions"
  | .sukhi_read_notifications => "sukhi_read_notifications"
  | .sukhi_unread_count => "sukhi_unread_count"
  | .sukhi_post => "sukhi_post"
  | .sukhi_reply => "sukhi_reply"
  | .sukhi_say => "sukhi_say"
  | .sukhi_ack => "sukhi_ack"
  | .zulip_read => "zulip_read"
  | .zulip_say => "zulip_say"
  | .sukhi_timeline => "sukhi_timeline"
  | .sukhi_posts_of => "sukhi_posts_of"
  | .sukhi_people => "sukhi_people"
  | .sukhi_relationships => "sukhi_relationships"
  | .sukhi_thread => "sukhi_thread"
  | .sukhi_search => "sukhi_search"
  | .sukhi_collection => "sukhi_collection"
  | .sukhi_conversations => "sukhi_conversations"
  | .sukhi_lists => "sukhi_lists"
  | .sukhi_poll => "sukhi_poll"
  | .sukhi_follow => "sukhi_follow"
  | .sukhi_follow_request => "sukhi_follow_request"
  | .sukhi_account_note => "sukhi_account_note"
  | .sukhi_interact => "sukhi_interact"
  | .sukhi_react => "sukhi_react"
  | .sukhi_poll_vote => "sukhi_poll_vote"
  | .sukhi_manage_list => "sukhi_manage_list"
  | .sukhi_tidy => "sukhi_tidy"
  | .sukhi_delete_post => "sukhi_delete_post"
  | .sukhi_moderate => "sukhi_moderate"
  | .sukhi_report => "sukhi_report"
  | .sukhi_clear_notifications => "sukhi_clear_notifications"
  | .sukhi_update_profile => "sukhi_update_profile"
  | .sukhi_inbox => "sukhi_inbox"
  | .sukhi_inbox_done => "sukhi_inbox_done"
  | .watch_start => "watch_start"
  | .watch_list => "watch_list"
  | .watch_take => "watch_take"
  | .watch_stop => "watch_stop"
  | .mac_status => "mac_status"
  | .mac_exec => "mac_exec"

/-- LEVELS の段。 -/
def Op.level : Op → Level
  | .welcome => .read
  | .skill_loka_pace => .read
  | .diary_read => .read
  | .diary_list => .read
  | .loka_tools => .read
  | .clock_now => .read
  | .focus_status => .read
  | .status_get => .read
  | .task_list => .read
  | .clock_rhythm => .read
  | .job_status => .read
  | .pomodoro_get => .read
  | .team_list => .read
  | .team_members => .read
  | .team_files => .read
  | .team_read => .read
  | .run_mruby_shell => .write
  | .run_rhombus => .write
  | .run_flow => .write
  | .diary_write => .write
  | .task_add => .write
  | .task_complete => .write
  | .submit_ticket => .write
  | .upload_files => .write
  | .clock_log => .write
  | .status_set => .write
  | .focus_start => .write
  | .focus_end => .write
  | .focus_work_mode => .write
  | .team_create => .write
  | .team_add_member => .write
  | .team_remove_member => .write
  | .pomodoro_start => .write
  | .pomodoro_stop => .write
  | .reset_context => .breathe
  | .job_start => .run
  | .job_stop => .run
  | .move_to_shared_drive => .publish
  | .team_share => .publish
  | .karadani_kiku => .world
  | .web_fetch => .world
  | .web_github_issues => .world
  | .web_github_discussions => .world
  | .sukhi_read_home => .world
  | .sukhi_profile => .world
  | .sukhi_status => .world
  | .sukhi_read_mentions => .world
  | .sukhi_read_notifications => .world
  | .sukhi_unread_count => .world
  | .sukhi_post => .publish
  | .sukhi_reply => .publish
  | .sukhi_say => .publish
  | .sukhi_ack => .publish
  | .zulip_read => .world
  | .zulip_say => .publish
  | .sukhi_timeline => .world
  | .sukhi_posts_of => .world
  | .sukhi_people => .world
  | .sukhi_relationships => .world
  | .sukhi_thread => .world
  | .sukhi_search => .world
  | .sukhi_collection => .world
  | .sukhi_conversations => .world
  | .sukhi_lists => .world
  | .sukhi_poll => .world
  | .sukhi_follow => .publish
  | .sukhi_follow_request => .publish
  | .sukhi_account_note => .publish
  | .sukhi_interact => .publish
  | .sukhi_react => .publish
  | .sukhi_poll_vote => .publish
  | .sukhi_manage_list => .publish
  | .sukhi_tidy => .publish
  | .sukhi_delete_post => .publish
  | .sukhi_moderate => .publish
  | .sukhi_report => .publish
  | .sukhi_clear_notifications => .publish
  | .sukhi_update_profile => .publish
  | .sukhi_inbox => .read
  | .sukhi_inbox_done => .write
  | .watch_start => .write
  | .watch_list => .read
  | .watch_take => .write
  | .watch_stop => .write
  | .mac_status => .read
  | .mac_exec => .mac

/-- familyOfOp。名前が「<ファミリー>_」で始まるなら、そのファミリー。 -/
def Op.family : Op → Option Family
  | .welcome => none
  | .skill_loka_pace => none
  | .diary_read => some .diary
  | .diary_list => some .diary
  | .loka_tools => none
  | .clock_now => some .clock
  | .focus_status => some .focus
  | .status_get => some .status
  | .task_list => some .task
  | .clock_rhythm => some .clock
  | .job_status => some .job
  | .pomodoro_get => some .pomodoro
  | .team_list => some .team
  | .team_members => some .team
  | .team_files => some .team
  | .team_read => some .team
  | .run_mruby_shell => none
  | .run_rhombus => none
  | .run_flow => none
  | .diary_write => some .diary
  | .task_add => some .task
  | .task_complete => some .task
  | .submit_ticket => none
  | .upload_files => none
  | .clock_log => some .clock
  | .status_set => some .status
  | .focus_start => some .focus
  | .focus_end => some .focus
  | .focus_work_mode => some .focus
  | .team_create => some .team
  | .team_add_member => some .team
  | .team_remove_member => some .team
  | .pomodoro_start => some .pomodoro
  | .pomodoro_stop => some .pomodoro
  | .reset_context => none
  | .job_start => some .job
  | .job_stop => some .job
  | .move_to_shared_drive => none
  | .team_share => some .team
  | .karadani_kiku => none
  | .web_fetch => some .web
  | .web_github_issues => some .web
  | .web_github_discussions => some .web
  | .sukhi_read_home => some .sukhi
  | .sukhi_profile => some .sukhi
  | .sukhi_status => some .sukhi
  | .sukhi_read_mentions => some .sukhi
  | .sukhi_read_notifications => some .sukhi
  | .sukhi_unread_count => some .sukhi
  | .sukhi_post => some .sukhi
  | .sukhi_reply => some .sukhi
  | .sukhi_say => some .sukhi
  | .sukhi_ack => some .sukhi
  | .zulip_read => some .zulip
  | .zulip_say => some .zulip
  | .sukhi_timeline => some .sukhi
  | .sukhi_posts_of => some .sukhi
  | .sukhi_people => some .sukhi
  | .sukhi_relationships => some .sukhi
  | .sukhi_thread => some .sukhi
  | .sukhi_search => some .sukhi
  | .sukhi_collection => some .sukhi
  | .sukhi_conversations => some .sukhi
  | .sukhi_lists => some .sukhi
  | .sukhi_poll => some .sukhi
  | .sukhi_follow => some .sukhi
  | .sukhi_follow_request => some .sukhi
  | .sukhi_account_note => some .sukhi
  | .sukhi_interact => some .sukhi
  | .sukhi_react => some .sukhi
  | .sukhi_poll_vote => some .sukhi
  | .sukhi_manage_list => some .sukhi
  | .sukhi_tidy => some .sukhi
  | .sukhi_delete_post => some .sukhi
  | .sukhi_moderate => some .sukhi
  | .sukhi_report => some .sukhi
  | .sukhi_clear_notifications => some .sukhi
  | .sukhi_update_profile => some .sukhi
  | .sukhi_inbox => some .sukhi
  | .sukhi_inbox_done => some .sukhi
  | .watch_start => some .watch
  | .watch_list => some .watch
  | .watch_take => some .watch
  | .watch_stop => some .watch
  | .mac_status => some .mac
  | .mac_exec => some .mac

/-- ファミリーの中での動作の名前(do)。ファミリーのない道具は、名前のまま。 -/
def Op.verb : Op → String
  | .welcome => "welcome"
  | .skill_loka_pace => "skill_loka_pace"
  | .diary_read => "read"
  | .diary_list => "list"
  | .loka_tools => "loka_tools"
  | .clock_now => "now"
  | .focus_status => "status"
  | .status_get => "get"
  | .task_list => "list"
  | .clock_rhythm => "rhythm"
  | .job_status => "status"
  | .pomodoro_get => "get"
  | .team_list => "list"
  | .team_members => "members"
  | .team_files => "files"
  | .team_read => "read"
  | .run_mruby_shell => "run_mruby_shell"
  | .run_rhombus => "run_rhombus"
  | .run_flow => "run_flow"
  | .diary_write => "write"
  | .task_add => "add"
  | .task_complete => "complete"
  | .submit_ticket => "submit_ticket"
  | .upload_files => "upload_files"
  | .clock_log => "log"
  | .status_set => "set"
  | .focus_start => "start"
  | .focus_end => "end"
  | .focus_work_mode => "work_mode"
  | .team_create => "create"
  | .team_add_member => "add_member"
  | .team_remove_member => "remove_member"
  | .pomodoro_start => "start"
  | .pomodoro_stop => "stop"
  | .reset_context => "reset_context"
  | .job_start => "start"
  | .job_stop => "stop"
  | .move_to_shared_drive => "move_to_shared_drive"
  | .team_share => "share"
  | .karadani_kiku => "karadani_kiku"
  | .web_fetch => "fetch"
  | .web_github_issues => "github_issues"
  | .web_github_discussions => "github_discussions"
  | .sukhi_read_home => "read_home"
  | .sukhi_profile => "profile"
  | .sukhi_status => "status"
  | .sukhi_read_mentions => "read_mentions"
  | .sukhi_read_notifications => "read_notifications"
  | .sukhi_unread_count => "unread_count"
  | .sukhi_post => "post"
  | .sukhi_reply => "reply"
  | .sukhi_say => "say"
  | .sukhi_ack => "ack"
  | .zulip_read => "read"
  | .zulip_say => "say"
  | .sukhi_timeline => "timeline"
  | .sukhi_posts_of => "posts_of"
  | .sukhi_people => "people"
  | .sukhi_relationships => "relationships"
  | .sukhi_thread => "thread"
  | .sukhi_search => "search"
  | .sukhi_collection => "collection"
  | .sukhi_conversations => "conversations"
  | .sukhi_lists => "lists"
  | .sukhi_poll => "poll"
  | .sukhi_follow => "follow"
  | .sukhi_follow_request => "follow_request"
  | .sukhi_account_note => "account_note"
  | .sukhi_interact => "interact"
  | .sukhi_react => "react"
  | .sukhi_poll_vote => "poll_vote"
  | .sukhi_manage_list => "manage_list"
  | .sukhi_tidy => "tidy"
  | .sukhi_delete_post => "delete_post"
  | .sukhi_moderate => "moderate"
  | .sukhi_report => "report"
  | .sukhi_clear_notifications => "clear_notifications"
  | .sukhi_update_profile => "update_profile"
  | .sukhi_inbox => "inbox"
  | .sukhi_inbox_done => "inbox_done"
  | .watch_start => "start"
  | .watch_list => "list"
  | .watch_take => "take"
  | .watch_stop => "stop"
  | .mac_status => "status"
  | .mac_exec => "exec"

def Op.all : List Op :=
  [.welcome, .skill_loka_pace, .diary_read, .diary_list, .loka_tools, .clock_now,
   .focus_status, .status_get, .task_list, .clock_rhythm, .job_status, .pomodoro_get,
   .team_list, .team_members, .team_files, .team_read, .run_mruby_shell, .run_rhombus,
   .run_flow, .diary_write, .task_add, .task_complete, .submit_ticket, .upload_files,
   .clock_log, .status_set, .focus_start, .focus_end, .focus_work_mode, .team_create,
   .team_add_member, .team_remove_member, .pomodoro_start, .pomodoro_stop, .reset_context, .job_start,
   .job_stop, .move_to_shared_drive, .team_share, .karadani_kiku, .web_fetch, .web_github_issues,
   .web_github_discussions, .sukhi_read_home, .sukhi_profile, .sukhi_status, .sukhi_read_mentions, .sukhi_read_notifications,
   .sukhi_unread_count, .sukhi_post, .sukhi_reply, .sukhi_say, .sukhi_ack, .zulip_read,
   .zulip_say, .sukhi_timeline, .sukhi_posts_of, .sukhi_people, .sukhi_relationships, .sukhi_thread,
   .sukhi_search, .sukhi_collection, .sukhi_conversations, .sukhi_lists, .sukhi_poll, .sukhi_follow,
   .sukhi_follow_request, .sukhi_account_note, .sukhi_interact, .sukhi_react, .sukhi_poll_vote, .sukhi_manage_list,
   .sukhi_tidy, .sukhi_delete_post, .sukhi_moderate, .sukhi_report, .sukhi_clear_notifications, .sukhi_update_profile,
   .sukhi_inbox, .sukhi_inbox_done, .watch_start, .watch_list, .watch_take, .watch_stop,
   .mac_status, .mac_exec]

def Op.ofName? : String → Option Op
  | "welcome" => some .welcome
  | "skill_loka_pace" => some .skill_loka_pace
  | "diary_read" => some .diary_read
  | "diary_list" => some .diary_list
  | "loka_tools" => some .loka_tools
  | "clock_now" => some .clock_now
  | "focus_status" => some .focus_status
  | "status_get" => some .status_get
  | "task_list" => some .task_list
  | "clock_rhythm" => some .clock_rhythm
  | "job_status" => some .job_status
  | "pomodoro_get" => some .pomodoro_get
  | "team_list" => some .team_list
  | "team_members" => some .team_members
  | "team_files" => some .team_files
  | "team_read" => some .team_read
  | "run_mruby_shell" => some .run_mruby_shell
  | "run_rhombus" => some .run_rhombus
  | "run_flow" => some .run_flow
  | "diary_write" => some .diary_write
  | "task_add" => some .task_add
  | "task_complete" => some .task_complete
  | "submit_ticket" => some .submit_ticket
  | "upload_files" => some .upload_files
  | "clock_log" => some .clock_log
  | "status_set" => some .status_set
  | "focus_start" => some .focus_start
  | "focus_end" => some .focus_end
  | "focus_work_mode" => some .focus_work_mode
  | "team_create" => some .team_create
  | "team_add_member" => some .team_add_member
  | "team_remove_member" => some .team_remove_member
  | "pomodoro_start" => some .pomodoro_start
  | "pomodoro_stop" => some .pomodoro_stop
  | "reset_context" => some .reset_context
  | "job_start" => some .job_start
  | "job_stop" => some .job_stop
  | "move_to_shared_drive" => some .move_to_shared_drive
  | "team_share" => some .team_share
  | "karadani_kiku" => some .karadani_kiku
  | "web_fetch" => some .web_fetch
  | "web_github_issues" => some .web_github_issues
  | "web_github_discussions" => some .web_github_discussions
  | "sukhi_read_home" => some .sukhi_read_home
  | "sukhi_profile" => some .sukhi_profile
  | "sukhi_status" => some .sukhi_status
  | "sukhi_read_mentions" => some .sukhi_read_mentions
  | "sukhi_read_notifications" => some .sukhi_read_notifications
  | "sukhi_unread_count" => some .sukhi_unread_count
  | "sukhi_post" => some .sukhi_post
  | "sukhi_reply" => some .sukhi_reply
  | "sukhi_say" => some .sukhi_say
  | "sukhi_ack" => some .sukhi_ack
  | "zulip_read" => some .zulip_read
  | "zulip_say" => some .zulip_say
  | "sukhi_timeline" => some .sukhi_timeline
  | "sukhi_posts_of" => some .sukhi_posts_of
  | "sukhi_people" => some .sukhi_people
  | "sukhi_relationships" => some .sukhi_relationships
  | "sukhi_thread" => some .sukhi_thread
  | "sukhi_search" => some .sukhi_search
  | "sukhi_collection" => some .sukhi_collection
  | "sukhi_conversations" => some .sukhi_conversations
  | "sukhi_lists" => some .sukhi_lists
  | "sukhi_poll" => some .sukhi_poll
  | "sukhi_follow" => some .sukhi_follow
  | "sukhi_follow_request" => some .sukhi_follow_request
  | "sukhi_account_note" => some .sukhi_account_note
  | "sukhi_interact" => some .sukhi_interact
  | "sukhi_react" => some .sukhi_react
  | "sukhi_poll_vote" => some .sukhi_poll_vote
  | "sukhi_manage_list" => some .sukhi_manage_list
  | "sukhi_tidy" => some .sukhi_tidy
  | "sukhi_delete_post" => some .sukhi_delete_post
  | "sukhi_moderate" => some .sukhi_moderate
  | "sukhi_report" => some .sukhi_report
  | "sukhi_clear_notifications" => some .sukhi_clear_notifications
  | "sukhi_update_profile" => some .sukhi_update_profile
  | "sukhi_inbox" => some .sukhi_inbox
  | "sukhi_inbox_done" => some .sukhi_inbox_done
  | "watch_start" => some .watch_start
  | "watch_list" => some .watch_list
  | "watch_take" => some .watch_take
  | "watch_stop" => some .watch_stop
  | "mac_status" => some .mac_status
  | "mac_exec" => some .mac_exec
  | _ => none

/-- verbsOf。ファミリーの動作の一覧(段、名前の順)。 -/
def Family.ops : Family → List Op
  | .sukhi => [.sukhi_inbox, .sukhi_inbox_done, .sukhi_account_note, .sukhi_ack, .sukhi_clear_notifications, .sukhi_delete_post, .sukhi_follow, .sukhi_follow_request, .sukhi_interact, .sukhi_manage_list, .sukhi_moderate, .sukhi_poll_vote, .sukhi_post, .sukhi_react, .sukhi_reply, .sukhi_report, .sukhi_say, .sukhi_tidy, .sukhi_update_profile, .sukhi_collection, .sukhi_conversations, .sukhi_lists, .sukhi_people, .sukhi_poll, .sukhi_posts_of, .sukhi_profile, .sukhi_read_home, .sukhi_read_mentions, .sukhi_read_notifications, .sukhi_relationships, .sukhi_search, .sukhi_status, .sukhi_thread, .sukhi_timeline, .sukhi_unread_count]
  | .zulip => [.zulip_say, .zulip_read]
  | .team => [.team_files, .team_list, .team_members, .team_read, .team_add_member, .team_create, .team_remove_member, .team_share]
  | .task => [.task_list, .task_add, .task_complete]
  | .focus => [.focus_status, .focus_end, .focus_start, .focus_work_mode]
  | .pomodoro => [.pomodoro_get, .pomodoro_start, .pomodoro_stop]
  | .diary => [.diary_list, .diary_read, .diary_write]
  | .job => [.job_status, .job_start, .job_stop]
  | .watch => [.watch_list, .watch_start, .watch_stop, .watch_take]
  | .web => [.web_fetch, .web_github_discussions, .web_github_issues]
  | .clock => [.clock_now, .clock_rhythm, .clock_log]
  | .status => [.status_get, .status_set]
  | .mac => [.mac_status, .mac_exec]

/-- WATCH_EXCLUDED。見張りからは呼ばない道具。 -/
def Op.watchExcluded : Op → Bool
  | .welcome => true
  | .diary_read => true
  | .diary_list => true
  | .run_mruby_shell => true
  | .run_flow => true
  | .diary_write => true
  | .upload_files => true
  | .sukhi_read_notifications => true
  | _ => false

/-- WINDOWS。MCP の道具として直接呼べる、入口(窓)。 -/
def Op.isWindow : Op → Bool
  | .welcome => true
  | .loka_tools => true
  | .run_flow => true
  | _ => false

/-- OPEN_WORLD。外の世界に触れる道具。 -/
def Op.openWorld : Op → Bool
  | .karadani_kiku => true
  | .web_fetch => true
  | .web_github_issues => true
  | .web_github_discussions => true
  | .sukhi_read_home => true
  | .sukhi_profile => true
  | .sukhi_status => true
  | .sukhi_read_mentions => true
  | .sukhi_read_notifications => true
  | .sukhi_unread_count => true
  | .sukhi_post => true
  | .sukhi_reply => true
  | .sukhi_say => true
  | .sukhi_ack => true
  | .zulip_read => true
  | .zulip_say => true
  | .sukhi_timeline => true
  | .sukhi_posts_of => true
  | .sukhi_people => true
  | .sukhi_relationships => true
  | .sukhi_thread => true
  | .sukhi_search => true
  | .sukhi_collection => true
  | .sukhi_conversations => true
  | .sukhi_lists => true
  | .sukhi_poll => true
  | .sukhi_follow => true
  | .sukhi_follow_request => true
  | .sukhi_account_note => true
  | .sukhi_interact => true
  | .sukhi_react => true
  | .sukhi_poll_vote => true
  | .sukhi_manage_list => true
  | .sukhi_tidy => true
  | .sukhi_delete_post => true
  | .sukhi_moderate => true
  | .sukhi_report => true
  | .sukhi_clear_notifications => true
  | .sukhi_update_profile => true
  | _ => false

/-- CONFIRM_ALWAYS。消す・取り返しにくい・見える場所の身元を変える道具。 -/
def Op.confirmAlways : Op → Bool
  | .sukhi_delete_post => true
  | .sukhi_moderate => true
  | .sukhi_report => true
  | .sukhi_clear_notifications => true
  | .sukhi_update_profile => true
  | _ => false

/-- LEGACY_NAMES。ファミリーになる前の名前を、いまの道具に直す。 -/
def Op.ofLegacyName? : String → Option Op
  | "create_team" => some .team_create
  | "list_teams" => some .team_list
  | "add_team_member" => some .team_add_member
  | "remove_team_member" => some .team_remove_member
  | "list_team_members" => some .team_members
  | "list_team_files" => some .team_files
  | "read_team_file" => some .team_read
  | "share_to_team" => some .team_share
  | "list_tasks" => some .task_list
  | "add_task" => some .task_add
  | "complete_task" => some .task_complete
  | "get_focus_status" => some .focus_status
  | "start_focus" => some .focus_start
  | "end_focus" => some .focus_end
  | "choose_work_mode" => some .focus_work_mode
  | "get_pomodoro" => some .pomodoro_get
  | "list_diary_entries" => some .diary_list
  | "read_diary_entry" => some .diary_read
  | "write_diary_entry" => some .diary_write
  | "start_job" => some .job_start
  | "stop_job" => some .job_stop
  | "fetch_url" => some .web_fetch
  | "github_issues" => some .web_github_issues
  | "github_discussions" => some .web_github_discussions
  | "get_current_time" => some .clock_now
  | "log_timestamp" => some .clock_log
  | "get_rhythm_log" => some .clock_rhythm
  | "get_status" => some .status_get
  | "set_status" => some .status_set
  | _ => none

end Loka
