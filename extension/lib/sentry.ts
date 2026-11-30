// A manual client and scope rather than Sentry.init, so the extension does not
// touch the global hub. Disabled when no DSN was injected at build time.
import { BrowserClient, defaultStackParser, getDefaultIntegrations, makeFetchTransport, Scope } from "@sentry/browser";

const dsn = process.env.EXTENSION_PUBLIC_SENTRY_DSN;

// These three patch globals, which Sentry advises against in extensions.
const unwanted = new Set(["BrowserApiErrors", "Breadcrumbs", "GlobalHandlers"]);

const scope = new Scope();
scope.setClient(
  new BrowserClient({
    dsn,
    enabled: Boolean(dsn),
    transport: makeFetchTransport,
    stackParser: defaultStackParser,
    integrations: getDefaultIntegrations({}).filter((i) => !unwanted.has(i.name)),
  }),
);
scope.getClient()?.init();

export function reportError(err: unknown): void {
  scope.captureException(err);
}

export function reportUncaughtErrors(): void {
  addEventListener("error", (e) => reportError((e as ErrorEvent).error ?? (e as ErrorEvent).message));
  addEventListener("unhandledrejection", (e) => reportError((e as PromiseRejectionEvent).reason));
}
