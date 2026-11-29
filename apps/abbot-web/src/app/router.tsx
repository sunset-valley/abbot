import {
  Navigate,
  useParams,
  Outlet,
  createBrowserRouter,
  useLocation,
} from "react-router";
import { Spinner } from "@/components/ui/spinner";
import { LoginPage } from "@/features/auth/login-page";
import { primaryTenantId, useSession } from "@/features/auth/session";
import { LibraryHome, WikiHome } from "@/features/library/library-home";
import { AgentFormPage } from "@/features/computers/agent-form-page";
import { ComputerPage } from "@/features/computers/computer-page";
import { ComputersPage } from "@/features/computers/computers-page";
import { ConnectComputerPage } from "@/features/computers/connect-computer-page";
import { SettingsLayout } from "@/features/settings/settings-layout";
import { GeneralSettings } from "@/features/settings/settings-page";
import { RoomPage } from "@/features/rooms/room-page";
import { ChatHome, RoomsLayout } from "@/features/rooms/rooms-layout";
import { AppShell } from "./app-shell";
import { RouteError } from "./route-error";
import { t } from "@/i18n";

function FullPageSpinner() {
  return (
    <div className="grid h-full place-items-center text-faint">
      <Spinner />
    </div>
  );
}

function RequireSession() {
  const session = useSession();
  const location = useLocation();
  if (session.isPending) return <FullPageSpinner />;
  if (session.isError)
    return (
      <div className="grid h-full place-items-center text-muted">
        {t("app.serverUnreachable")}
      </div>
    );
  if (!session.data)
    return (
      <Navigate
        to="/login"
        replace
        state={{ from: location.pathname + location.search }}
      />
    );
  return <Outlet />;
}

function HomeRedirect() {
  const session = useSession();
  const tenantId = session.data ? primaryTenantId(session.data) : undefined;
  if (!tenantId)
    return (
      <div className="grid h-full place-items-center text-muted">
        {t("app.noTenant")}
      </div>
    );
  return <Navigate to={`/t/${tenantId}/rooms`} replace />;
}

/** Agents now live under their computer; keeps old settings links working. */
function ToComputers() {
  const { tenantId = "" } = useParams();
  return <Navigate to={`/t/${tenantId}/settings/computers`} replace />;
}

export const router = createBrowserRouter([
  { path: "/login", element: <LoginPage />, errorElement: <RouteError /> },
  {
    element: <RequireSession />,
    errorElement: <RouteError />,
    children: [
      { index: true, element: <HomeRedirect /> },
      // The Computer CLI opens this exact path; keep it outside the tenant.
      { path: "/connect-computer", element: <ConnectComputerPage /> },
      {
        path: "/t/:tenantId",
        element: <AppShell />,
        children: [
          { index: true, element: <Navigate to="rooms" replace /> },
          {
            path: "rooms",
            element: <RoomsLayout />,
            children: [
              { index: true, element: <ChatHome /> },
              { path: ":roomId", element: <RoomPage /> },
            ],
          },
          { path: "library", element: <LibraryHome /> },
          { path: "wiki", element: <WikiHome /> },
          {
            path: "settings",
            element: <SettingsLayout />,
            children: [
              { index: true, element: <GeneralSettings /> },
              { path: "computers", element: <ComputersPage /> },
              { path: "computers/:computerId", element: <ComputerPage /> },
              {
                path: "computers/:computerId/agents/new",
                element: <AgentFormPage />,
              },
              {
                path: "computers/:computerId/agents/:agentId",
                element: <AgentFormPage />,
              },
              // Agents live under their computer; keep old links working.
              { path: "agents", element: <ToComputers /> },
              { path: "agents/:agentId", element: <ToComputers /> },
            ],
          },
        ],
      },
    ],
  },
  {
    path: "*",
    element: <Navigate to="/" replace />,
    errorElement: <RouteError />,
  },
]);
