import { isRouteErrorResponse, useRouteError } from "react-router";
import { Button } from "@/components/ui/button";

/** Last-resort error screen for any route that throws while rendering. */
export function RouteError() {
  const error = useRouteError();
  const detail = isRouteErrorResponse(error)
    ? `${error.status} ${error.statusText}`
    : error instanceof Error
      ? error.message
      : undefined;
  return (
    <div className="grid h-full place-items-center p-6">
      <div className="max-w-sm text-center">
        <h1 className="text-lg font-semibold">页面出错了</h1>
        <p className="mt-1.5 text-muted">刷新页面通常可以恢复。</p>
        {detail && (
          <p className="mt-3 font-mono text-[12px] break-all text-faint">
            {detail}
          </p>
        )}
        <Button className="mt-5" onClick={() => window.location.reload()}>
          刷新页面
        </Button>
      </div>
    </div>
  );
}
