const PERMANENT = new Set([404, 413, 422]);

export default {
  async email(message, env) {
    const answer = await fetch(`${env.INBOX_URL}/v1/ingest`, {
      method: "POST",
      headers: {
        Authorization: `Bearer ${env.INBOX_INGEST_KEY}`,
        "Content-Type": "message/rfc822",
        "Envelope-From": message.from,
        "Envelope-To": message.to,
      },
      body: await new Response(message.raw).arrayBuffer(),
    });
    if (answer.ok) return;
    if (PERMANENT.has(answer.status)) {
      message.setReject("This address does not take the message");
      return;
    }
    throw new Error(`inbox answered ${answer.status}`);
  },
};
