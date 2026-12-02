import React, { useCallback, useEffect, useRef, useState } from "react";
import { createRoot } from "react-dom/client";
import { Excalidraw, restore, restoreElements, serializeAsJSON } from "@excalidraw/excalidraw";
import "@excalidraw/excalidraw/index.css";
import "./style.css";

const clientId = `browser-${crypto.randomUUID()}`;

function stripViewportState(appState) {
  if (!appState) return appState;
  const { scrollX, scrollY, zoom, ...rest } = appState;
  return rest;
}

function restoreForEditor(scene, api) {
  const sanitized = JSON.parse(serializeAsJSON(
    scene.elements || [],
    scene.appState || {},
    scene.files || {},
    "local",
  ));
  return restore(
    sanitized,
    api ? api.getAppState() : null,
    api ? api.getSceneElements() : null,
    { refreshDimensions: true, repairBindings: true },
  );
}

function App() {
  const [initialScene, setInitialScene] = useState(null);
  const [status, setStatus] = useState("Connecting");
  const [autoFit, setAutoFit] = useState(true);
  const autoFitRef = useRef(true);
  const apiRef = useRef(null);
  const revisionRef = useRef(0);
  const saveTimerRef = useRef(null);
  const pendingSceneRef = useRef(null);
  const suppressUntilRef = useRef(0);
  const lastSceneJSONRef = useRef("");
  const initialFittedRef = useRef(false);

  useEffect(() => {
    autoFitRef.current = autoFit;
  }, [autoFit]);

  const fitSceneToViewport = useCallback((api, elements, animate = true, force = false) => {
    if (!api || (!force && !autoFitRef.current)) return;
    const visible = (elements || []).filter((el) => el && !el.isDeleted);
    if (visible.length === 0) return;
    suppressUntilRef.current = Math.max(suppressUntilRef.current, Date.now() + (animate ? 600 : 300));
    requestAnimationFrame(() => {
      api.scrollToContent(visible, {
        fitToContent: true,
        viewportZoomFactor: 0.85,
        animate,
        duration: 250,
      });
    });
  }, []);

  const refreshTextMetrics = useCallback((api) => {
    if (!api) return;
    const current = api.getSceneElements();
    if (!current || current.length === 0) return;
    const refreshed = restoreElements(current, current, {
      refreshDimensions: true,
      repairBindings: true,
    });
    suppressUntilRef.current = Math.max(suppressUntilRef.current, Date.now() + 400);
    api.updateScene({ elements: refreshed });
    fitSceneToViewport(api, refreshed, false);
  }, [fitSceneToViewport]);

  const applySnapshot = useCallback((snapshot, source = "server") => {
    revisionRef.current = snapshot.revision;
    const api = apiRef.current;
    if (source === clientId && api) {
      setStatus(`Saved · revision ${snapshot.revision}`);
      return;
    }
    const restored = restoreForEditor(snapshot.scene, api);
    if (!api) {
      setInitialScene(restored);
      setStatus(`Connected · revision ${snapshot.revision}`);
      return;
    }
    if (saveTimerRef.current) {
      clearTimeout(saveTimerRef.current);
      saveTimerRef.current = null;
    }
    suppressUntilRef.current = Date.now() + 600;
    api.updateScene({
      elements: restored.elements,
      appState: stripViewportState(restored.appState),
      commitToHistory: true,
    });
    const files = Object.values(restored.files || {});
    if (files.length > 0) api.addFiles(files);
    fitSceneToViewport(api, restored.elements, true);
    setStatus(`Synced · revision ${snapshot.revision}`);
  }, [fitSceneToViewport]);

  const reload = useCallback(async () => {
    const response = await fetch("/api/scene", { cache: "no-store" });
    if (!response.ok) throw new Error(`load failed: HTTP ${response.status}`);
    applySnapshot(await response.json());
  }, [applySnapshot]);

  useEffect(() => {
    reload().catch((error) => setStatus(error.message));
    const events = new EventSource("/api/events");
    events.addEventListener("scene", (message) => {
      try {
        const event = JSON.parse(message.data);
        applySnapshot({ revision: event.revision, scene: event.scene }, event.source);
      } catch (error) {
        setStatus(`Sync error · ${error.message}`);
      }
    });
    events.onerror = () => setStatus("Reconnecting");
    const onFontsLoaded = () => refreshTextMetrics(apiRef.current);
    if (document.fonts) {
      document.fonts.addEventListener("loadingdone", onFontsLoaded);
      document.fonts.ready.then(onFontsLoaded);
    }
    return () => {
      events.close();
      clearTimeout(saveTimerRef.current);
      if (document.fonts) {
        document.fonts.removeEventListener("loadingdone", onFontsLoaded);
      }
    };
  }, [applySnapshot, refreshTextMetrics, reload]);

  const save = useCallback(async () => {
    const scene = pendingSceneRef.current;
    if (!scene) return;
    const expectedRevision = revisionRef.current;
    setStatus("Saving");
    try {
      const response = await fetch("/api/scene", {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ scene, expectedRevision, clientId }),
      });
      const snapshot = await response.json();
      if (response.status === 409) {
        applySnapshot(snapshot, "conflict");
        setStatus(`Conflict resolved · revision ${snapshot.revision}`);
        return;
      }
      if (!response.ok) throw new Error(snapshot.error || `HTTP ${response.status}`);
      revisionRef.current = snapshot.revision;
      setStatus(`Saved · revision ${snapshot.revision}`);
    } catch (error) {
      setStatus(`Save failed · ${error.message}`);
    }
  }, [applySnapshot]);

  const onChange = useCallback((elements, appState, files) => {
    if (Date.now() < suppressUntilRef.current) return;
    const serialized = serializeAsJSON(elements, appState, files, "local");
    if (serialized === lastSceneJSONRef.current) return;
    lastSceneJSONRef.current = serialized;
    pendingSceneRef.current = JSON.parse(serialized);
    clearTimeout(saveTimerRef.current);
    saveTimerRef.current = setTimeout(save, 300);
  }, [save]);

  if (!initialScene) {
    return <main className="loading"><strong>Excalidraw MCP</strong><span>{status}</span></main>;
  }

  return (
    <main className="editor">
      <div className="status-bar">
        <div className="status" role="status">{status}</div>
        <button
          type="button"
          className={`autofit-toggle ${autoFit ? "is-on" : ""}`}
          onClick={() => {
            const next = !autoFit;
            setAutoFit(next);
            if (next && apiRef.current) {
              fitSceneToViewport(apiRef.current, apiRef.current.getSceneElements(), true, true);
            }
          }}
          title="Automatically fit all elements in view on incoming updates"
        >
          Auto-fit: {autoFit ? "On" : "Off"}
        </button>
      </div>
      <Excalidraw
        initialData={initialScene}
        excalidrawAPI={(api) => {
          apiRef.current = api;
          if (api && !initialFittedRef.current) {
            initialFittedRef.current = true;
            fitSceneToViewport(api, initialScene.elements, false);
          }
        }}
        onChange={onChange}
        UIOptions={{ canvasActions: { loadScene: false } }}
      />
    </main>
  );
}

createRoot(document.getElementById("root")).render(
  <React.StrictMode><App /></React.StrictMode>,
);
