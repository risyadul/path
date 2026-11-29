/*
 * Response bodies in the exact shape the Go API sends, produced by
 * server/api (eventRow.toEvent) from ClickHouse rows. Empty context values
 * arrive as null, not "", and network.status and duration_ms can be null.
 * Keep these in sync with spec/openapi/api.v1.yaml instead of hand-editing
 * them into the shape the dashboard would like.
 */

/** GET /projects/{id}/events/live: an event with every context value empty, and a full one. */
export const serverLivePage = {
  events: [
    {
      event_id: "019bc460-d00b-7000-8000-000000000000",
      event: "$network",
      type: "track",
      timestamp: "2026-11-18T11:06:40.000Z",
      received_at: "2026-11-18T11:06:40.000Z",
      anonymous_id: "019bc460-0000-7000-8000-00000000000a",
      user_id: "u-42",
      person_id: "019bc460-0000-7000-8000-0000000000cc",
      session_id: "019bc460-0000-7000-8000-0000000000bb",
      screen: {
        name: null,
        seq: null,
        previous: null,
      },
      properties: {},
      properties_truncated: true,
      context: {
        app: {
          version: null,
          build: null,
        },
        os: {
          name: null,
          version: null,
        },
        device: {
          model: null,
          manufacturer: null,
        },
        network: {
          type: null,
          carrier: null,
        },
        locale: null,
        sdk: {
          name: null,
          version: null,
        },
      },
      element: null,
      network: {
        method: "POST",
        path: "/v1/orders/:id",
        status: 201,
        duration_ms: 84.5,
      },
    },
    {
      event_id: "019bc460-d00a-7000-8000-000000000000",
      event: "$autocapture",
      type: "autocapture",
      timestamp: "2026-11-18T11:06:40.123Z",
      received_at: "2026-11-18T11:06:40.500Z",
      anonymous_id: "019bc460-0000-7000-8000-00000000000a",
      user_id: null,
      person_id: "019bc460-0000-7000-8000-0000000000aa",
      session_id: "019bc460-0000-7000-8000-0000000000bb",
      screen: {
        name: "Checkout",
        seq: 4,
        previous: "Cart",
      },
      properties: {
        plan: "pro",
      },
      context: {
        app: {
          version: "5.2.0",
          build: "520",
        },
        os: {
          name: "Android",
          version: "15",
        },
        device: {
          model: "22071212AG",
          manufacturer: "Xiaomi",
        },
        network: {
          type: "wifi",
          carrier: null,
        },
        locale: "id-ID",
        sdk: {
          name: "path-android",
          version: "0.1.0",
        },
      },
      element: {
        selector: "Button#pay",
        path_id: "a1b2",
        interaction: "tap",
        target: {
          class: "android.widget.Button",
          res_id: "pay",
          text: "Pay",
        },
        x_dp: 120.5,
        y_dp: 640,
      },
      network: null,
    },
  ],
  next_cursor: "opaque",
}

/** The same network event as the API sends it when the request never completed. */
export const serverNetworkEventWithoutStatus = {
  ...serverLivePage.events[0],
  event_id: "019bc460-d00c-7000-8000-000000000000",
  network: { method: "GET", path: "/v1/cart", status: null, duration_ms: null },
}
