/**
 * Точка входа браузерного клиента. Монтирует приложение в элемент #root.
 */

import "@fontsource-variable/inter/index.css";
import "./styles/app.css";
import { createRoot } from "react-dom/client";
import { App } from "./App";

/**
 * Монтирует корневой компонент приложения.
 */
createRoot(document.getElementById("root")!).render(<App />);
