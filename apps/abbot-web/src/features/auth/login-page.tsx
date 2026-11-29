import { useState, type FormEvent } from "react";
import { Navigate, useLocation, useNavigate } from "react-router";
import { Button } from "@/components/ui/button";
import { Field } from "@/components/ui/input";
import { Logo } from "@/components/ui/logo";
import { ApiError } from "@/lib/api";
import { useLogin, useSession } from "./session";
import { t } from "@/i18n";

function loginErrorMessage(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.status === 401) return t("auth.error.invalid");
    if (error.status === 429) return t("auth.error.tooMany");
    return error.message;
  }
  return t("auth.error.network");
}

export function LoginPage() {
  const session = useSession();
  const login = useLogin();
  const navigate = useNavigate();
  const location = useLocation();
  const [identifier, setIdentifier] = useState("");
  const [password, setPassword] = useState("");

  const from = (location.state as { from?: string } | null)?.from ?? "/";
  if (session.data) return <Navigate to={from} replace />;

  const submit = (event: FormEvent) => {
    event.preventDefault();
    login.mutate(
      { identifier: identifier.trim(), password },
      { onSuccess: () => void navigate(from, { replace: true }) },
    );
  };

  return (
    <div className="grid min-h-full place-items-center p-6">
      <div className="w-full max-w-[380px]">
        <Logo className="mb-10" />
        <h1 className="text-[26px] leading-tight font-semibold tracking-tight">
          {t("auth.welcome")}
        </h1>
        <p className="mt-1.5 mb-8 text-muted">{t("auth.subtitle")}</p>
        <form onSubmit={submit} className="flex flex-col gap-4" noValidate>
          <Field
            label={t("auth.email")}
            type="email"
            autoComplete="username"
            required
            value={identifier}
            onChange={(e) => setIdentifier(e.target.value)}
          />
          <Field
            label={t("auth.password")}
            type="password"
            autoComplete="current-password"
            required
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
          {login.isError && (
            <p
              role="alert"
              className="rounded-md bg-danger-soft px-3 py-2 text-[13px] text-danger"
            >
              {loginErrorMessage(login.error)}
            </p>
          )}
          <Button
            type="submit"
            size="lg"
            className="mt-2"
            loading={login.isPending}
            disabled={!identifier.trim() || !password}
          >
            {t("auth.signIn")}
          </Button>
        </form>
      </div>
    </div>
  );
}
