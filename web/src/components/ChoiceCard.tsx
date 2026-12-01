import { useId, useRef, useState } from "react";
import { api, ApiError, type ChoiceCard as Card } from "../api";
import { Icon } from "./Icon";

// A card of questions an agent asked the owner. Each question is one step:
// pick one option or, last, write your own answer. Picking an option moves
// to the next step; the last step sends every answer at once, as the
// owner's message. Once answered, the card shows the answers, read-only.

/** One step's draft: the option picked, or OTHER with the owner's words. */
type Draft = { option?: number; text: string };

const OTHER = -1;

export function ChoiceCard({
  card,
  messageId,
}: {
  card: Card;
  messageId: string;
}) {
  const qs = card.questions;
  const [step, setStep] = useState(0);
  const [drafts, setDrafts] = useState<Draft[]>(() =>
    qs.map(() => ({ text: "" })),
  );
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const otherBox = useRef<HTMLTextAreaElement>(null);
  const name = useId();

  if (card.answered_at && card.answers) {
    return <Answered card={card} />;
  }

  const q = qs[step];
  const draft = drafts[step];
  const last = step === qs.length - 1;
  const ready = (d: Draft) =>
    d.option !== undefined && (d.option !== OTHER || d.text.trim() !== "");

  const set = (patch: Partial<Draft>) =>
    setDrafts((ds) => ds.map((d, i) => (i === step ? { ...d, ...patch } : d)));

  const pick = (option: number) => {
    set({ option });
    setError("");
    if (option === OTHER) {
      requestAnimationFrame(() => otherBox.current?.focus());
    } else if (!last) {
      setStep(step + 1);
    }
  };

  const submit = async () => {
    const first = drafts.findIndex((d) => !ready(d));
    if (first >= 0) {
      setStep(first);
      return;
    }
    setBusy(true);
    setError("");
    try {
      await api.answerCard(
        messageId,
        card.id,
        drafts.map((d, i) =>
          d.option === OTHER
            ? { option: qs[i].options.length, other: true, text: d.text.trim() }
            : { option: d.option! },
        ),
      );
      // The card turns into its answered form when the message update
      // arrives.
    } catch (e) {
      setError(
        e instanceof ApiError && e.code === "CARD_ANSWERED"
          ? "These questions were answered already."
          : e instanceof Error
            ? e.message
            : "Couldn't send your answers.",
      );
    } finally {
      setBusy(false);
    }
  };

  // Until the answers are sent, the owner can move between questions
  // freely; Send checks them all.
  const next = () => {
    if (!last) setStep(step + 1);
    else if (ready(draft)) void submit();
  };

  return (
    <section
      className="choice-card"
      aria-label={card.title || "Question"}
      onKeyDown={(e) => {
        // 1–9 pick an option, unless the owner is typing their own answer.
        if (busy || e.target instanceof HTMLTextAreaElement) return;
        if (e.metaKey || e.ctrlKey || e.altKey) return;
        const n = Number(e.key);
        if (Number.isInteger(n) && n >= 1 && n <= q.options.length + 1) {
          e.preventDefault();
          pick(n > q.options.length ? OTHER : n - 1);
        }
      }}
    >
      <header className="choice-card-head">
        <Icon name="question" size={15} />
        <span className="choice-card-title">
          {card.title || (qs.length > 1 ? "Questions" : "Question")}
        </span>
        {qs.length > 1 && (
          <span
            className="choice-steps"
            aria-label={`Step ${step + 1} of ${qs.length}`}
          >
            {qs.map((qq, i) => (
              <button
                key={i}
                type="button"
                className={`choice-dot${i === step ? " current" : ""}${ready(drafts[i]) ? " done" : ""}`}
                onClick={() => setStep(i)}
                disabled={busy}
                aria-label={`Question ${i + 1}${ready(drafts[i]) ? ", answered" : ""}`}
                aria-current={i === step ? "step" : undefined}
                title={qq.question}
              />
            ))}
            <button
              type="button"
              className="choice-arrow"
              onClick={() => setStep(step - 1)}
              disabled={busy || step === 0}
              aria-label="Previous question"
            >
              <Icon name="chevronLeft" size={14} />
            </button>
            <span className="meta">
              {step + 1}/{qs.length}
            </span>
            <button
              type="button"
              className="choice-arrow"
              onClick={() => setStep(step + 1)}
              disabled={busy || last}
              aria-label="Next question"
            >
              <Icon name="chevronRight" size={14} />
            </button>
          </span>
        )}
      </header>
      <fieldset className="choice-body" disabled={busy}>
        <legend className="choice-question">{q.question}</legend>
        <div className="choice-options" role="radiogroup">
          {q.options.map((o, i) => (
            <label
              key={i}
              className={`choice-option${draft.option === i ? " selected" : ""}`}
            >
              <input
                type="radio"
                name={`${name}-${step}`}
                checked={draft.option === i}
                onChange={() => pick(i)}
                // A click on the picked option still moves on.
                onClick={() => draft.option === i && !last && pick(i)}
              />
              <span className="choice-option-text">
                <span className="choice-label">{o.label}</span>
                {o.description && (
                  <span className="choice-desc">{o.description}</span>
                )}
              </span>
              <kbd className="choice-key">{i + 1}</kbd>
            </label>
          ))}
          <label
            className={`choice-option${draft.option === OTHER ? " selected" : ""}`}
          >
            <input
              type="radio"
              name={`${name}-${step}`}
              checked={draft.option === OTHER}
              onChange={() => pick(OTHER)}
            />
            <span className="choice-option-text">
              <span className="choice-label">Something else</span>
              {draft.option !== OTHER && (
                <span className="choice-desc">Write your own answer</span>
              )}
            </span>
            <kbd className="choice-key">{q.options.length + 1}</kbd>
          </label>
          {draft.option === OTHER && (
            <textarea
              ref={otherBox}
              className="choice-other"
              rows={2}
              maxLength={2000}
              placeholder="Your answer"
              value={draft.text}
              onChange={(e) => set({ text: e.target.value })}
              onKeyDown={(e) => {
                if (
                  e.key === "Enter" &&
                  !e.shiftKey &&
                  !e.nativeEvent.isComposing
                ) {
                  e.preventDefault();
                  next();
                }
              }}
            />
          )}
        </div>
      </fieldset>
      {error && <p className="choice-error small">{error}</p>}
      <footer className="choice-foot">
        <button
          className="primary"
          onClick={next}
          disabled={busy || (last && !ready(draft))}
        >
          {last ? (busy ? "Sending…" : "Send") : "Next"}
          {!last && <Icon name="chevronRight" size={14} />}
        </button>
      </footer>
    </section>
  );
}

function Answered({ card }: { card: Card }) {
  return (
    <section
      className="choice-card answered"
      aria-label={card.title || "Question"}
    >
      <header className="choice-card-head">
        <Icon name="check" size={15} />
        <span className="choice-card-title">
          {card.title || (card.questions.length > 1 ? "Questions" : "Question")}
        </span>
        <span className="meta">Answered</span>
      </header>
      <dl className="choice-answers">
        {card.questions.map((q, i) => (
          <div key={i}>
            <dt>{q.question}</dt>
            <dd>{card.answers?.[i]?.text}</dd>
          </div>
        ))}
      </dl>
    </section>
  );
}
