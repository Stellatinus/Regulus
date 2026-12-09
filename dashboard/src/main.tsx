import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "./fonts.css";
import { App } from "./App";
import { LanguageProvider } from "./i18n";
import { RootBoundary } from "./RootBoundary";
import { ThemeProvider } from "./theme";
import "./styles/index.css";
import "./shell/index.css";

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <ThemeProvider>
      <LanguageProvider>
        <RootBoundary>
          <App />
        </RootBoundary>
      </LanguageProvider>
    </ThemeProvider>
  </StrictMode>,
);
