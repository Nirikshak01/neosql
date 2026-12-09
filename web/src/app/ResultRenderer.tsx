import React from "react";
import "@openuidev/react-ui/styles/index.css";
import { Renderer } from "@openuidev/react-lang";
import { ThemeProvider, createTheme } from "@openuidev/react-ui";
import { library } from "../library";

const emberDarkTheme = createTheme({
  background: "#0B0B0F",
  foreground: "#13131A",
  textNeutralPrimary: "#F3F3F6",
  interactiveAccentDefault: "#FF5A1F",
  interactiveAccentHover: "#FF703D",
  borderDefault: "#2A2A33",
});

const emberLightTheme = createTheme({
  background: "#FFF4E6",
  foreground: "#FFF9F0",
  textNeutralPrimary: "#18181B",
  interactiveAccentDefault: "#FF5A1F",
  interactiveAccentHover: "#E5480F",
  borderDefault: "#E6D8C5",
});

export interface ResultRendererProps {
  theme: "dark" | "light";
  response: string | null;
  isStreaming: boolean;
  toolProvider: Record<string, (args: Record<string, unknown>) => Promise<unknown>>;
}

export default function ResultRenderer({
  theme,
  response,
  isStreaming,
  toolProvider,
}: ResultRendererProps) {
  return (
    <ThemeProvider
      mode={theme}
      lightTheme={emberLightTheme}
      darkTheme={emberDarkTheme}
    >
      <Renderer
        response={response}
        library={library}
        isStreaming={isStreaming}
        toolProvider={toolProvider}
      />
    </ThemeProvider>
  );
}
