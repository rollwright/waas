import { StrictMode, useCallback, useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import { api, type Me } from "./api";
import { App } from "./App";
import { SignIn } from "./SignIn";
import "./styles.css";

// Root asks who reads first: the deployments, or the way to sign in.
function Root() {
  const [me, setMe] = useState<Me | null>(null);
  const [error, setError] = useState("");
  const ask = useCallback(() => {
    api.me().then(setMe, (e) => setError(e instanceof Error ? e.message : String(e)));
  }, []);
  useEffect(ask, [ask]);

  if (error)
    return (
      <div className="page">
        <div className="error">Couldn't reach the UI: {error}</div>
      </div>
    );
  if (!me) return null;
  if (me.login && !me.user) return <SignIn providers={me.providers ?? []} />;
  return <App user={me.user} onSignedOut={ask} />;
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <Root />
  </StrictMode>,
);
