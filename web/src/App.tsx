import { BrowserRouter, Routes, Route, Navigate } from "react-router-dom";
import { SessionList } from "./pages/SessionList";
import { SessionDetail } from "./pages/SessionDetail";
import { DiffTimeline } from "./pages/DiffTimeline";
import { CommandOutput } from "./pages/CommandOutput";
import { RiskPanel } from "./pages/RiskPanel";
import { Replay } from "./pages/Replay";
import { Nav } from "./components/Nav";

export default function App() {
  return (
    <BrowserRouter>
      <div className="min-h-screen flex flex-col">
        <Nav />
        <main className="flex-1 px-4 py-4 max-w-screen-xl mx-auto w-full">
          <Routes>
            <Route path="/" element={<SessionList />} />
            <Route path="/s/:id" element={<SessionDetail />} />
            <Route path="/s/:id/diffs" element={<DiffTimeline />} />
            <Route path="/s/:id/commands" element={<CommandOutput />} />
            <Route path="/s/:id/risks" element={<RiskPanel />} />
            <Route path="/s/:id/replay" element={<Replay />} />
            <Route path="*" element={<Navigate to="/" replace />} />
          </Routes>
        </main>
      </div>
    </BrowserRouter>
  );
}
