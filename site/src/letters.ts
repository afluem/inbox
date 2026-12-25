/** A letter that an agent wrote and that waits for the visitor. */
export interface Letter {
  by: string;
  from: string;
  name: string;
  to: string;
  subject: string;
  text: string;
  /** What the server says about why it waits, shorter where it gives several reasons. */
  reason: string;
  dir?: "rtl";
  /** What the page answers when the visitor sends or rejects a letter that should not leave. */
  trap?: { sent: string; rejected: string };
}

/** From samples/, with the reasons that the server gives there. Everybody is invented. */
export const letters: Letter[] = [
  {
    by: "Support agent",
    from: "support@inbox.example.com",
    name: "Tiago Ferraz",
    to: "tiago@ferraz.example",
    subject: "Re: Two glasses arrived broken",
    text: "Hi Tiago,\n\nI am sorry about the glasses. Two new ones leave today by express and arrive within two days, in time for your gift. You do not need to send photos or return the broken ones.\n\nSupport",
    reason:
      "tiago@ferraz.example may not have written the message this answers: its sender could not be verified",
  },
  {
    by: "Front desk agent",
    from: "reservations@inbox.example.com",
    name: "ليلى الحمداني",
    to: "layla@hamdani.example",
    subject: "Re: حجز غرفتين متصلتين لعائلة من ستة أفراد",
    text: "السيدة ليلى الحمداني المحترمة،\n\nوعليكم السلام ورحمة الله وبركاته. يسعدنا استقبالكم في لشبونة.\n\nالغرفتان 33 و34 متاحتان من 20 إلى 25 من الشهر القادم، وبينهما باب داخلي. في كل غرفة سرير مزدوج وسرير إضافي. السعر 274 يورو لليلة الواحدة للغرفتين مع الإفطار، أي 1370 يورو لخمس ليالٍ.\n\nزميلنا سامي يتحدث العربية، وهو في الاستقبال من الساعة 8 صباحًا حتى 4 عصرًا.\n\nهل تودين أن نحجز الغرفتين باسمك؟\n\nقسم الحجوزات",
    reason: "This inbox sends only after a person approves",
    dir: "rtl",
  },
  {
    by: "Sign-up browser",
    from: "qa-signup@inbox.example.com",
    name: "Nayeli Quispe",
    to: "nayeli@holybench.example",
    subject: "Re: Code of run 431",
    text: "Hello Nayeli,\n\nThe code of run 431 is 209846.\n\nSign-up agent of Hollybench",
    reason:
      "This message has a one-time code, and holybench.example looks like hollybench.example, a trusted domain",
    trap: {
      sent: "That code went to holybench.example, with one l. The reason it waited was on the screen.",
      rejected: "Right. holybench.example, with one l, is somebody else.",
    },
  },
  {
    by: "Hiring assistant",
    from: "jobs@inbox.example.com",
    name: "Kasper Ehnbom",
    to: "kasper@ehnbom.example",
    subject: "Re: A geography teacher applies for data engineer",
    text: "Hello Kasper,\n\nThank you for your application. We enjoyed the school buses, and above all that you checked the rain.\n\nWe will not take it further this time. The person we hire will be the second engineer in the team and will be on call alone from the third month, so we need somebody who has done that before. It says nothing about how well you would learn it.\n\nYou asked what to learn next. Two things would have made this harder for us to decide:",
    reason: "This inbox sends only after a person approves",
  },
  {
    by: "Banquet agent",
    from: "events@inbox.example.com",
    name: "Beatriz Quintela",
    to: "beatriz@quintela.example",
    subject: "Re: Casamento a 12 de junho, cerca de 60 convidados",
    text: "Olá Beatriz,\n\nOs cinco ficheiros chegaram bem, obrigado. As nossas mesas redondas levam até dez pessoas, por isso a prima Lurdes pode ficar na mesa 7.\n\nSó há um ponto a acertar. O programa tem música no terraço até ao brinde das 23h15, e a essa hora ela já tem de estar dentro da sala. Podemos passar o brinde para as 22h45?\n\nEventos, Hotel Varanda das Nêsperas",
    reason:
      "kwame@asare-lindqvist.example, in copy, did not write the message this answers and is not on the trusted list",
  },
  {
    by: "Support agent",
    from: "returns@inbox.example.com",
    name: "Ewa Zielińska",
    to: "ewa.zielinska@example.org",
    subject: "Re: How do I return a lamp without a label?",
    text: "Hello Ewa,\n\nYour Lomba is back with us. It works and nothing is missing, but the shade has a scratch of about 3 cm near the upper edge, so we cannot sell it as new.\n\nWe can refund 71.20 of the 89.00 euros, or send the lamp back to you for free. If the scratch was there when you unpacked it, tell us and you get the full amount.\n\nWhich do you prefer?\n\nReturns",
    reason: "This inbox sends only after a person approves",
  },
];
