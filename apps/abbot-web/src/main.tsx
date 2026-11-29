import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { RouterProvider } from "react-router";
import { initTheme } from "./app/theme";
import { detectLocale, setLocale } from "./i18n";
import { router } from "./app/router";
import { isUnauthenticated } from "./lib/api";
import "@fontsource-variable/geist";
import "@fontsource-variable/noto-sans-sc";
import "./styles.css";

initTheme();
setLocale(detectLocale());

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      refetchOnWindowFocus: false,
      retry: (count, error) => !isUnauthenticated(error) && count < 2,
    },
  },
});

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  </StrictMode>,
);
