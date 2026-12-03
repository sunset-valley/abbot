import type { Agent, Message, RoutineCard as Card } from "../api";
import { useData } from "../data";
import { routinesUrl } from "../pages/RoutinesPage";
import { navigate } from "../router";
import { describeSchedule, inZone, untilRun } from "../routineSchedule";
import { browserZone, clock } from "../time";
import { AgentAvatar, agentColor } from "./Avatar";
import { Icon } from "./Icon";

const capitalize = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

/**
 * The routine an agent created, as it was then: its name, schedule and
 * prompt, with a link to the room's routines.
 */
export function RoutineCard({
  card,
  roomId,
  now = new Date(),
}: {
  card: Card;
  roomId: string;
  now?: Date;
}) {
  const tz = card.tz || browserZone();
  const once = !card.cron && !!card.at;
  // A one-off still ahead reads "tomorrow 16:00"; a past one its date.
  const schedule = once
    ? `Once · ${new Date(card.at!) > now ? untilRun(card.at!, tz, now) : inZone(card.at!, tz)}`
    : capitalize(describeSchedule(card.cron ?? ""));
  const url = routinesUrl(roomId);
  const open = (e: React.MouseEvent) => {
    e.preventDefault();
    navigate(url);
  };
  return (
    <div className="routine-card routine-made">
      <span className="routine-icon" aria-hidden>
        <Icon name={once ? "clock" : "refresh"} size={14} />
      </span>
      <div className="routine-main">
        <a className="routine-name" href={url} onClick={open}>
          {card.title}
        </a>
        <span className="muted small">
          {schedule}
          {card.tz && card.tz !== browserZone() && ` · ${card.tz}`}
        </span>
        {card.summary && <p className="routine-prompt small">{card.summary}</p>}
      </div>
      <a className="link small routine-open" href={url} onClick={open}>
        Open
        <Icon name="chevronRight" size={13} />
      </a>
    </div>
  );
}

/**
 * The system message that says an agent created a routine: the agent and
 * the time, then the card instead of the plain line.
 */
export function RoutineMade({ m, card }: { m: Message; card: Card }) {
  const { agents } = useData();
  const agent = agents.find((a) => a.id === card.agent_id);
  const name = agent?.name ?? m.body.match(/^@(\S+)/)?.[1] ?? "An agent";
  const who: Pick<Agent, "id" | "name" | "color"> = agent ?? {
    id: card.agent_id ?? name,
    name,
    color: "",
  };
  return (
    <article
      data-seq={m.seq}
      data-author={m.author_name}
      className="message from-agent routine-made-msg"
    >
      <div className="msg-col">
        <div className="msg-head">
          <AgentAvatar agent={who} size={20} />
          <span
            className="author"
            style={{
              color: `color-mix(in srgb, ${agentColor(who)} 72%, var(--fg))`,
            }}
          >
            {name}
          </span>
          <span className="meta">
            created a routine ·{" "}
            <time
              dateTime={m.created_at}
              title={new Date(m.created_at).toLocaleString()}
            >
              {clock(m.created_at)}
            </time>
          </span>
        </div>
        <RoutineCard card={card} roomId={m.room_id} />
      </div>
    </article>
  );
}
