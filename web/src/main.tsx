import React from "react";
import ReactDOM from "react-dom/client";
import "./app/styles.css";
import { App } from "./app/App";

const params = new URLSearchParams(window.location.search);
const embedToken = params.get("token") || undefined;

ReactDOM.createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <App embedToken={embedToken} />
  </React.StrictMode>
);
