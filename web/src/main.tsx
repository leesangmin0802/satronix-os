import { createRoot } from "react-dom/client";
import { AuthRoot } from "./auth-root";
import { initTheme } from "./theme";
import "./styles.css";

initTheme();

const root = document.getElementById("root");
if (!root) {
  throw new Error("Application root element is missing");
}

createRoot(root).render(<AuthRoot />);
