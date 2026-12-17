import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "./styles.css";
import { App } from "./App";
import { FloatingRoute } from "./components/FloatingShell";

function RootRouter() {
  const pathname = window.location.pathname;
  if (pathname.startsWith("/floating/")) {
    const windowId = decodeURIComponent(pathname.slice("/floating/".length));
    return <FloatingRoute windowId={windowId} />;
  }
  return <App />;
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <RootRouter />
  </StrictMode>,
);
