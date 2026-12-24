import { useCallback, useState } from 'react';
import type { DecisionNode } from '../types/api';
import { AgentProfilePanel } from './AgentProfilePanel';
import { AgentTokenPanel } from './AgentTokenPanel';
import { HandoffPanel } from './HandoffPanel';
import { ProblemAlert } from './ProblemAlert';

interface AgentBridgeViewProps {
  buId: string;
  nodes: DecisionNode[];
  initialNodeId?: string;
}

export function AgentBridgeView({ buId, nodes, initialNodeId }: AgentBridgeViewProps) {
  const [error, setError] = useState<unknown>(null);
  const [handoffResetSignal, setHandoffResetSignal] = useState(0);

  const handleProfileSaved = useCallback(() => {
    setHandoffResetSignal((prev) => prev + 1);
  }, []);

  return (
    <div className="form-stack">
      <ProblemAlert error={error} />

      <div className="grid-2">
        <div className="form-stack">
          <AgentProfilePanel onError={setError} onProfileSaved={handleProfileSaved} />
          <AgentTokenPanel onError={setError} />
        </div>

        <HandoffPanel
          buId={buId}
          nodes={nodes}
          initialNodeId={initialNodeId}
          resetSignal={handoffResetSignal}
          onError={setError}
        />
      </div>
    </div>
  );
}
