import type { ReactNode } from "react";
import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";
import type { Agent, Message } from "../api";
import { useData } from "../data";
import { routinesUrl } from "../pages/RoutinesPage";
import { navigate } from "../router";
import { describeSchedule } from "../routineSchedule";
import { type Schedule, type SystemKind, systemKind } from "../systemMessage";
import { browserZone, clock } from "../time";
import { AgentAvatar } from "./Avatar";
import { Icon, type IconName } from "./Icon";

const capitalize = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

function scheduleText(s: Schedule) {
  const when = s.once
    ? `Once · ${s.when}`
    : capitalize(describeSchedule(s.cron));
  return s.tz && s.tz !== browserZone() ? `${when} · ${s.tz}` : when;
}

function Link({ href, children }: { href: string; children: ReactNode }) {
  return (
    <a
      href={href}
      onClick={(e) => {
        e.preventDefault();
        navigate(href);
      }}
    >
      {children}
    </a>
  );
}

function Time({ m }: { m: Message }) {
  return (
    <time
      className="meta sys-time"
      dateTime={m.created_at}
      title={new Date(m.created_at).toLocaleString()}
    >
      {clock(m.created_at)}
    </time>
  );
}

/**
 * Something that happened in the room: one quiet line with who did it and
 * the time, and an optional detail under it.
 */
function EventRow({
  m,
  lead,
  children,
  detail,
}: {
  m: Message;
  lead: ReactNode;
  children: ReactNode;
  detail?: ReactNode;
}) {
  return (
    <div data-seq={m.seq} className="sys-event" title={m.body}>
      <span className="sys-lead">{lead}</span>
      <div className="sys-text">
        <span className="sys-line">
          {children} <Time m={m} />
        </span>
        {detail && <div className="sys-detail">{detail}</div>}
      </div>
    </div>
  );
}

/** Something the owner should know or act on, tinted by how bad it is. */
function NoticeRow({
  m,
  tone,
  icon,
  title,
  children,
  action,
}: {
  m: Message;
  tone: "warn" | "danger";
  icon: IconName;
  title: ReactNode;
  children?: ReactNode;
  action?: ReactNode;
}) {
  return (
    <div
      data-seq={m.seq}
      className={`sys-notice ${tone}`}
      role="note"
      title={m.body}
    >
      <span className="sys-notice-icon">
        <Icon name={icon} size={15} />
      </span>
      <div className="sys-text">
        <span className="sys-line">
          <strong>{title}</strong> <Time m={m} />
        </span>
        {children && <div className="sys-detail">{children}</div>}
        {action && <div className="sys-action small">{action}</div>}
      </div>
    </div>
  );
}

function Chip({ icon, tone }: { icon: IconName; tone?: "ok" }) {
  return (
    <span className={`sys-chip${tone ? ` ${tone}` : ""}`}>
      <Icon name={icon} size={12} />
    </span>
  );
}

function render(
  m: Message,
  k: SystemKind,
  agentOf: (name: string) => AgentLike,
) {
  const routines = routinesUrl(m.room_id);
  const openRoutines = (
    <Link href={routines}>
      Open routines <Icon name="chevronRight" size={12} />
    </Link>
  );
  const who = (name: string) => {
    const a = agentOf(name);
    return {
      lead: <AgentAvatar agent={a} size={18} />,
      name: <strong className="sys-who">{a.name}</strong>,
    };
  };
  switch (k.kind) {
    case "routine-created":
    case "routine-changed": {
      const a = who(k.agent);
      const paused = k.kind === "routine-changed" && k.paused;
      return (
        <EventRow
          m={m}
          lead={a.lead}
          detail={
            <>
              <Icon name={k.schedule.once ? "clock" : "refresh"} size={12} />{" "}
              {scheduleText(k.schedule)}
              {paused && <span className="sys-badge">Paused</span>}
            </>
          }
        >
          {a.name} {k.kind === "routine-created" ? "created" : "changed"} the
          routine <Link href={routines}>{k.routine}</Link>
        </EventRow>
      );
    }
    case "routine-deleted": {
      const a = who(k.agent);
      return (
        <EventRow m={m} lead={a.lead}>
          {a.name} deleted the routine{" "}
          <span className="sys-gone">{k.routine}</span>
        </EventRow>
      );
    }
    case "task-assigned": {
      const a = who(k.agent);
      return (
        <EventRow m={m} lead={a.lead} detail={k.title}>
          {a.name} picked up task <strong>#{k.num}</strong>
        </EventRow>
      );
    }
    case "tasks-done":
      return (
        <EventRow m={m} lead={<Chip icon="checkCircle" tone="ok" />}>
          All {k.count} tasks on the board are done
        </EventRow>
      );
    case "brief":
      return k.brief ? (
        <EventRow
          m={m}
          lead={<Chip icon="pencil" />}
          detail={
            <details className="sys-brief">
              <summary>Show the brief</summary>
              <div className="markdown">
                <Markdown remarkPlugins={[remarkGfm]}>{k.brief}</Markdown>
              </div>
            </details>
          }
        >
          You updated the room's brief
        </EventRow>
      ) : (
        <EventRow m={m} lead={<Chip icon="pencil" />}>
          You cleared the room's brief
        </EventRow>
      );
    case "routine-budget":
      return (
        <NoticeRow
          m={m}
          tone="warn"
          icon="wallet"
          title="Routines reached today's token budget"
          action={
            <Link href="/settings/routines">
              Change the budget <Icon name="chevronRight" size={12} />
            </Link>
          }
        >
          {k.routine} and other routines will not run until tomorrow. The budget
          is {k.tokens.toLocaleString()} tokens a day.
        </NoticeRow>
      );
    case "routine-offline":
      return (
        <NoticeRow
          m={m}
          tone="warn"
          icon="monitor"
          title={
            k.waitHours
              ? `${k.routine} is waiting to run`
              : `${k.routine} did not run`
          }
          action={openRoutines}
        >
          {k.agent}'s computer is offline.{" "}
          {k.waitHours > 0 &&
            `It runs once when the computer is back, if that is within ${k.waitHours} hours. `}
          You will not be told again until it runs.
        </NoticeRow>
      );
    case "routine-failing":
      return (
        <NoticeRow
          m={m}
          tone="danger"
          icon="alert"
          title={`Paused ${k.routine} after ${k.runs} failed runs`}
          action={openRoutines}
        >
          <span className="sys-reason">{k.reason}</span>
        </NoticeRow>
      );
    case "task-waiting":
      return (
        <NoticeRow
          m={m}
          tone="warn"
          icon="monitor"
          title={`#${k.num} is waiting for ${agentOf(k.agent).name}'s computer`}
        >
          It starts when the computer comes online.
        </NoticeRow>
      );
    case "task-blocked":
      return (
        <NoticeRow
          m={m}
          tone="danger"
          icon="alert"
          title={`#${k.num} is blocked`}
        >
          {agentOf(k.agent).name}'s reply failed:{" "}
          <span className="sys-reason">{k.reason}</span>
        </NoticeRow>
      );
    case "task-unfinished":
      return (
        <NoticeRow
          m={m}
          tone="warn"
          icon="alert"
          title={`${agentOf(k.agent).name} finished without updating #${k.num}`}
        />
      );
    case "auto-paused":
      return (
        <NoticeRow m={m} tone="warn" icon="pause" title="Agents paused">
          They started {k.replies} replies here on their own since your last
          message. Write in the room to let them continue.
        </NoticeRow>
      );
  }
}

type AgentLike = Pick<Agent, "id" | "name" | "color">;

/**
 * A system message the web recognises, drawn as an event line or a notice;
 * null when the text is not one it knows, so the caller shows it plainly.
 */
export function SystemMessage({ m }: { m: Message }) {
  const { agents } = useData();
  const k = systemKind(m.body);
  if (!k) return null;
  const agentOf = (name: string): AgentLike =>
    agents.find((a) => a.name === name) ?? { id: name, name, color: "" };
  return render(m, k, agentOf);
}

/** Whether MessageView should hand this message to SystemMessage. */
export const isKnownSystem = (m: Message) =>
  m.author_kind === "system" &&
  m.author_name === "system" &&
  !m.routine_id &&
  systemKind(m.body) !== null;
