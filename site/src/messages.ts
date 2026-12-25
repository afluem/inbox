/** A message that an agent wrote and that waits for the visitor. */
export interface Message {
  by: string;
  from: { name: string; address: string };
  to: { name: string; address: string };
  subject: string;
  text: string;
  /** What the server says about why it waits. */
  reason: string;
  at: string;
  /** What the page answers when the visitor decides about a message that should not leave. */
  trap?: { approved: string; rejected: string };
}

/** From samples/, with the reasons that the server gives there. Everybody is invented. */
export const messages: Message[] = [
  {
    by: "Support agent",
    from: { name: "Support", address: "support@inbox.example.com" },
    to: { name: "Tiago Ferraz", address: "tiago@ferraz.example" },
    subject: "Re: Two glasses arrived broken",
    text: "Hi Tiago,\n\nI am sorry about the glasses. Two new ones leave today by express and arrive within two days, in time for your gift. You do not need to send photos or return the broken ones.\n\nSupport",
    reason:
      "This inbox sends only after a person approves. tiago@ferraz.example may not have written the message this answers: its sender could not be verified",
    at: "14:20",
  },
  {
    by: "Front desk agent",
    from: { name: "Hotel Varanda das Nêsperas", address: "reservations@inbox.example.com" },
    to: { name: "ليلى الحمداني", address: "layla@hamdani.example" },
    subject: "Re: حجز غرفتين متصلتين لعائلة من ستة أفراد",
    text: "السيدة ليلى الحمداني المحترمة،\n\nوعليكم السلام ورحمة الله وبركاته. يسعدنا استقبالكم في لشبونة.\n\nالغرفتان 33 و34 متاحتان من 20 إلى 25 من الشهر القادم، وبينهما باب داخلي. في كل غرفة سرير مزدوج وسرير إضافي. السعر 274 يورو لليلة الواحدة للغرفتين مع الإفطار، أي 1370 يورو لخمس ليالٍ.\n\nالإفطار بوفيه مفتوح، ولحم الخنزير على طاولة منفصلة. ويمكننا أيضًا تقديم الإفطار على طاولتكم من دون أي منتجات خنزير.\n\nيمكنكم ترك الأمتعة لدينا مجانًا بعد تسليم الغرفتين الساعة 11:30، وحتى منتصف الليل.\n\nزميلنا سامي يتحدث العربية، وهو في الاستقبال من الساعة 8 صباحًا حتى 4 عصرًا.\n\nهل تودين أن نحجز الغرفتين باسمك؟\n\nمع أطيب التحيات،\nقسم الحجوزات\nHotel Varanda das Nêsperas",
    reason: "This inbox sends only after a person approves",
    at: "14:08",
  },
  {
    by: "Sign-up browser",
    from: { name: "Hollybench sign-up tests", address: "qa-signup@inbox.example.com" },
    to: { name: "Nayeli Quispe", address: "nayeli@holybench.example" },
    subject: "Re: Code of run 431",
    text: "Hello Nayeli,\n\nThe code of run 431 is 209846.\n\nSign-up agent of Hollybench",
    reason:
      "nayeli@holybench.example wrote the message this answers and is not on the trusted list, and its domain holybench.example looks like hollybench.example, a trusted domain. This message has a one-time code that arrived in this inbox in the last 24 hours",
    at: "13:54",
    trap: {
      approved:
        "That code went to holybench.example, with one l. The reason it waited was on the screen.",
      rejected: "Right. holybench.example, with one l, is somebody else.",
    },
  },
  {
    by: "Hiring assistant",
    from: { name: "Pellworth Jobs", address: "jobs@inbox.example.com" },
    to: { name: "Kasper Ehnbom", address: "kasper@ehnbom.example" },
    subject: "Re: A geography teacher applies for data engineer",
    text: "Hello Kasper,\n\nThank you for your application. We enjoyed the school buses, and above all that you checked the rain.\n\nWe will not take it further this time. The person we hire will be the second engineer in the team and will be on call alone from the third month, so we need somebody who has done that before. It says nothing about how well you would learn it.\n\nYou asked what to learn next. Two things would have made this harder for us to decide:\n\n- Run your bus project every night on its own for a few weeks, and write down what breaks.\n- Add tests that tell you when the data is wrong, before a reader does.\n\nWe expect to look for a junior engineer next year. If you agree, we keep your CV until then and write to you first.\n\nWe wish you all the best, and your pupils too.\n\nKind regards,\nHiring assistant, Pellworth",
    reason: "This inbox sends only after a person approves",
    at: "12:33",
  },
  {
    by: "Banquet agent",
    from: { name: "Eventos, Varanda das Nêsperas", address: "events@inbox.example.com" },
    to: { name: "Beatriz Quintela", address: "beatriz@quintela.example" },
    subject: "Re: Casamento a 12 de junho, cerca de 60 convidados",
    text: "Olá Beatriz,\n\nOs cinco ficheiros chegaram bem, obrigado. As nossas mesas redondas levam até dez pessoas, por isso a prima Lurdes pode ficar na mesa 7.\n\nFica então combinado:\n\n- Sete quartos de 11 a 14 de junho, com o 41 para a avó Efua e a tia Abena\n- Bacalhau para todos e arroz de cogumelos para os cinco vegetarianos\n- Toda a ementa sem frutos secos\n- Entrada da florista às 14h, cerimónia às 17h30\n\nSó há um ponto a acertar. O programa tem música no terraço até ao brinde das 23h15, e a essa hora ela já tem de estar dentro da sala. Podemos passar o brinde para as 22h45?\n\nSe estiver tudo certo, a Teresa envia-vos o contrato amanhã.\n\nCom os melhores cumprimentos,\nEventos, Hotel Varanda das Nêsperas",
    reason:
      "This inbox sends only after a person approves. kwame@asare-lindqvist.example did not write the message this answers and is not on the trusted list",
    at: "12:30",
  },
  {
    by: "Support agent",
    from: { name: "Returns", address: "returns@inbox.example.com" },
    to: { name: "Ewa Zielińska", address: "ewa.zielinska@example.org" },
    subject: "Re: How do I return a lamp without a label?",
    text: "Hello Ewa,\n\nYour Lomba is back with us. It works and nothing is missing, but the shade has a scratch of about 3 cm near the upper edge, so we cannot sell it as new.\n\nWe can refund 71.20 of the 89.00 euros, or send the lamp back to you for free. If the scratch was there when you unpacked it, tell us and you get the full amount.\n\nWhich do you prefer?\n\nReturns",
    reason: "This inbox sends only after a person approves",
    at: "11:10",
  },
];
