import { useState, type FormEvent } from "react";
import { Navigate, useLocation, useNavigate } from "react-router";
import { Button } from "@/components/ui/button";
import { Field } from "@/components/ui/input";
import { Logo } from "@/components/ui/logo";
import { ApiError } from "@/lib/api";
import { useLogin, useSession } from "./session";

function loginErrorMessage(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.status === 401) return "邮箱或密码不正确";
    if (error.status === 429) return "尝试次数过多，请稍后再试";
    return error.message;
  }
  return "无法连接服务器，请稍后再试";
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
          欢迎回来
        </h1>
        <p className="mt-1.5 mb-8 text-muted">
          登录后继续和你的 Agent 一起工作。
        </p>
        <form onSubmit={submit} className="flex flex-col gap-4" noValidate>
          <Field
            label="邮箱"
            type="email"
            autoComplete="username"
            required
            value={identifier}
            onChange={(e) => setIdentifier(e.target.value)}
          />
          <Field
            label="密码"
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
            登录
          </Button>
        </form>
      </div>
    </div>
  );
}
