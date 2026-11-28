import { Wordmark } from "@/components/path-mark"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { EventTypeTag } from "@/features/live/event-type"
import { apiErrorCode, ApiError, isApiErrorStatus } from "@/lib/api"
import { login, meQueryKey } from "@/lib/api/auth"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { useNavigate } from "@tanstack/react-router"
import { TriangleAlertIcon } from "lucide-react"
import { useId, useRef, useState, type SubmitEvent } from "react"

type Credentials = { email: string; password: string }

function isRejectedCredentials(error: unknown): boolean {
  return (
    isApiErrorStatus(error, 401) ||
    apiErrorCode(error) === "invalid_credentials"
  )
}

export function loginErrorMessage(error: unknown): string {
  if (isRejectedCredentials(error)) {
    return "The email or password is incorrect."
  }
  if (isApiErrorStatus(error, 429) || apiErrorCode(error) === "rate_limited") {
    return "Too many sign-in attempts. Wait a minute, then try again."
  }
  if (
    error instanceof ApiError &&
    (error.details.kind === "network" || error.details.kind === "timeout")
  ) {
    return "Can't reach Path. Check your connection and try again."
  }
  return "Something went wrong on our side. Try again in a moment."
}

export function LoginPage({ destination }: { destination: string }) {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const errorId = useId()
  const passwordRef = useRef<HTMLInputElement>(null)
  const emailRef = useRef<HTMLInputElement>(null)
  const [missing, setMissing] = useState<"email" | "password" | null>(null)

  const signIn = useMutation({
    mutationFn: (credentials: Credentials) => login(credentials),
    onSuccess: async () => {
      queryClient.removeQueries({ queryKey: meQueryKey })
      await navigate({ href: destination, replace: true })
    },
    onError: () => {
      if (passwordRef.current) passwordRef.current.value = ""
      passwordRef.current?.focus()
    },
  })

  function onSubmit(event: SubmitEvent<HTMLFormElement>) {
    event.preventDefault()
    const data = new FormData(event.currentTarget)
    const field = (name: string) => {
      const value = data.get(name)
      return typeof value === "string" ? value : ""
    }
    const email = field("email").trim()
    const password = field("password")
    if (!email || !password) {
      const empty = email ? "password" : "email"
      setMissing(empty)
      signIn.reset()
      ;(empty === "email" ? emailRef : passwordRef).current?.focus()
      return
    }
    setMissing(null)
    signIn.mutate({ email, password })
  }

  let message: string | null = null
  if (missing) message = "Enter your email and password."
  else if (signIn.isError) message = loginErrorMessage(signIn.error)
  const credentialsRejected =
    signIn.isError && isRejectedCredentials(signIn.error)

  return (
    <div className="grid min-h-full lg:grid-cols-[minmax(0,1.1fr)_minmax(22rem,0.9fr)]">
      <aside
        aria-hidden="true"
        className="hidden flex-col justify-between border-r border-rule bg-[linear-gradient(var(--rule)_1px,transparent_1px)] bg-size-[100%_2rem] p-12 lg:flex"
      >
        <Wordmark />
        <div className="max-w-[30rem] bg-surface py-4 pr-4">
          <p className="text-xl font-medium tracking-tight">
            See what people do in your apps, as it happens.
          </p>
          <p className="mt-4 max-w-sm text-text-muted">
            Events, screens and taps from your mobile apps, kept on your own
            servers.
          </p>
        </div>
        <div className="flex w-fit flex-wrap gap-4 bg-surface pr-2">
          <EventTypeTag type="track" />
          <EventTypeTag type="screen" />
          <EventTypeTag type="autocapture" />
          <EventTypeTag type="network_error" />
        </div>
      </aside>
      <main id="main" tabIndex={-1} className="grid place-items-center p-8">
        <form
          noValidate
          aria-labelledby="sign-in-title"
          className="grid w-full max-w-[22rem] gap-4"
          onSubmit={onSubmit}
        >
          <span className="lg:hidden">
            <Wordmark />
          </span>
          <div>
            <h1 id="sign-in-title">Sign in</h1>
            <p className="mt-1 text-text-muted">
              Use the account your Path admin created for you.
            </p>
          </div>
          <div aria-live="assertive">
            {message ? (
              <p
                id={errorId}
                role="alert"
                className="flex items-start gap-2 border-l-2 border-danger bg-danger-tint px-3 py-2"
              >
                <TriangleAlertIcon
                  aria-hidden="true"
                  className="mt-0.5 size-4 shrink-0 text-danger"
                />
                {message}
              </p>
            ) : null}
          </div>
          <div className="grid gap-1">
            <label htmlFor="email" className="font-medium">
              Email
            </label>
            <Input
              ref={emailRef}
              id="email"
              name="email"
              type="email"
              autoComplete="username"
              placeholder="you@company.example"
              className="h-9"
              aria-invalid={missing === "email" || credentialsRejected}
              aria-describedby={message ? errorId : undefined}
            />
          </div>
          <div className="grid gap-1">
            <label htmlFor="password" className="font-medium">
              Password
            </label>
            <Input
              ref={passwordRef}
              id="password"
              name="password"
              type="password"
              autoComplete="current-password"
              className="h-9"
              aria-invalid={missing === "password" || credentialsRejected}
              aria-describedby={message ? errorId : undefined}
            />
          </div>
          <Button type="submit" size="lg" disabled={signIn.isPending}>
            {signIn.isPending ? "Signing in…" : "Sign in"}
          </Button>
        </form>
      </main>
    </div>
  )
}
