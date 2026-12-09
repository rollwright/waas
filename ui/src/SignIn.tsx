import { signInURL, type Provider } from "./api";

// SignIn is the way in when the UI signs people in: one button per provider.
export function SignIn({ providers }: { providers: Provider[] }) {
  return (
    <div className="signin">
      <div className="card">
        <div className="brand">
          <img src="/favicon.svg" alt="" height="32" />
          <span>WaaS</span>
          <span className="muted">deployments</span>
        </div>
        <p className="muted">Sign in to see the deployments.</p>
        {providers.map((p) => (
          <a key={p.name} className="button" href={signInURL(p)}>
            Sign in with {p.title}
          </a>
        ))}
      </div>
    </div>
  );
}
