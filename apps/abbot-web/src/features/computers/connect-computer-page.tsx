import { Monitor } from "lucide-react";
import { useState } from "react";
import { useLocation } from "react-router";
import { Button } from "@/components/ui/button";
import { Logo } from "@/components/ui/logo";
import { primaryTenantId, useSession } from "@/features/auth/session";
import { t } from "@/i18n";
import { ApiError } from "@/lib/api";
import {
  callbackUrl,
  parseConnectRequest,
  type ConnectRequest,
} from "./connect-request";
import { createEnrollment } from "./queries";

type Outcome = "done" | "cancelled" | "failed";

function Frame({ children }: { children: React.ReactNode }) {
  return (
    <div className="grid h-full place-items-center bg-canvas p-6">
      <div className="flex w-full max-w-md flex-col gap-5 rounded-xl border border-line bg-surface p-7 shadow-card">
        <Logo />
        {children}
      </div>
    </div>
  );
}

/**
 * /connect-computer: the Computer CLI opens this with a PKCE request. Nothing
 * is authorized until the signed-in Human clicks Connect, so a link alone
 * cannot enrol a machine into their account.
 */
export function ConnectComputerPage() {
  const location = useLocation();
  const session = useSession();
  const [request] = useState(() => parseConnectRequest(location.search));
  const [pending, setPending] = useState(false);
  const [outcome, setOutcome] = useState<Outcome>();

  if (!request)
    return (
      <Frame>
        <p className="text-muted">{t("connect.invalid")}</p>
      </Frame>
    );

  const tenantId = session.data ? primaryTenantId(session.data) : undefined;

  const go = (url: string, next: Outcome) => {
    setOutcome(next);
    window.location.assign(url);
  };

  const approve = async (connect: ConnectRequest) => {
    if (!tenantId) return;
    setPending(true);
    try {
      const authorization = await createEnrollment(tenantId, {
        display_name: connect.displayName,
        redirect_uri: connect.redirectUri,
        code_challenge: connect.codeChallenge,
        ...(connect.computerId && { computer_id: connect.computerId }),
      });
      go(
        callbackUrl(connect, {
          code: authorization.authorization_code,
          enrollmentId: authorization.enrollment_id,
        }),
        "done",
      );
    } catch (error) {
      setPending(false);
      if (error instanceof ApiError && error.code === "LOCAL_COMPUTER_REMOVED")
        go(callbackUrl(connect, { error: "local_computer_removed" }), "failed");
      else setOutcome("failed");
    }
  };

  const cancel = () => {
    // Only a replacement has a cancel answer the CLI understands; a new
    // enrollment simply times out on the computer.
    if (request.computerId)
      go(
        callbackUrl(request, { error: "local_computer_replacement_cancelled" }),
        "cancelled",
      );
    else setOutcome("cancelled");
  };

  if (outcome)
    return (
      <Frame>
        <p className={outcome === "failed" ? "text-danger" : "text-muted"}>
          {t(
            outcome === "done"
              ? "connect.done"
              : outcome === "cancelled"
                ? "connect.cancelled"
                : "connect.failed",
          )}
        </p>
      </Frame>
    );

  return (
    <Frame>
      <div className="flex items-center gap-3">
        <span className="grid size-10 place-items-center rounded-lg bg-accent-soft text-accent">
          <Monitor className="size-5" />
        </span>
        <h1 className="text-lg font-semibold">{t("connect.title")}</h1>
      </div>
      <p className="text-muted">
        {t("connect.body", { name: request.displayName })}
      </p>
      {request.computerId && (
        <p className="rounded-md bg-marker-soft px-3 py-2 text-[13px] text-marker">
          {t("connect.replace", { name: request.displayName })}
        </p>
      )}
      <p className="text-[12.5px] text-faint">
        {session.data?.identity.account.email}
      </p>
      <div className="flex justify-end gap-2">
        <Button variant="ghost" onClick={cancel} disabled={pending}>
          {t("connect.cancel")}
        </Button>
        <Button
          onClick={() => void approve(request)}
          loading={pending}
          disabled={!tenantId}
        >
          {t("connect.approve")}
        </Button>
      </div>
    </Frame>
  );
}
