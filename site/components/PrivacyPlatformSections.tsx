// What every site on the platform says about hosting, server log files and
// audience measurement. The wording is the same on every site, so each site
// copies this file unchanged; a change is made here and copied again.

export default function PrivacyPlatformSections(
  { lang }: Readonly<{ lang: "de" | "en" }>,
) {
  return lang === "de" ? <German /> : <English />;
}

function German() {
  return (
    <>
      <h2>Hosting</h2>
      <p>
        Diese Website läuft auf Servern der OVH GmbH, Oskar-Jäger-Straße 173,
        50825 Köln, im Rechenzentrum Limburg (Deutschland). Die beim Besuch
        anfallenden Daten werden ausschließlich dort verarbeitet; eine
        Übermittlung in Länder außerhalb der Europäischen Union findet nicht
        statt. Rechtsgrundlage ist das berechtigte Interesse an einer sicheren
        und effizienten Bereitstellung der Website (Art. 6 Abs. 1 lit. f DSGVO).
      </p>

      <h2>Server-Logfiles</h2>
      <p>
        Bei jedem Aufruf dieser Website erfasst der Server automatisch
        Informationen, die Ihr Browser übermittelt:
      </p>
      <ul>
        <li>aufgerufene Seite bzw. Datei</li>
        <li>Datum und Uhrzeit des Zugriffs</li>
        <li>HTTP-Statuscode und übertragene Datenmenge</li>
        <li>
          Website, von der aus Sie auf diese Seite gelangt sind (Referrer)
        </li>
        <li>Browsertyp und -version sowie Betriebssystem</li>
        <li>IP-Adresse</li>
      </ul>
      <p>
        Diese Daten dienen dem störungsfreien Betrieb und der Sicherheit der
        Website. Rechtsgrundlage ist Art. 6 Abs. 1 lit. f DSGVO. Die Logfiles
        werden nach spätestens sieben Tagen gelöscht.
      </p>
      <p>
        Aus den Logfiles wird zu jedem Aufruf ein Datensatz ohne IP-Adresse
        gespeichert: die übrigen oben genannten Angaben, das Land und der
        Netzbetreiber, die sich aus der IP-Adresse ergeben, sowie der unter
        „Reichweitenmessung ohne Cookies“ beschriebene Prüfwert. Diese
        Datensätze werden nach 180 Tagen gelöscht.
      </p>

      <h2>Reichweitenmessung ohne Cookies</h2>
      <p>
        Diese Website setzt keine Cookies und bindet keine Analyse- oder
        Werbedienste von Drittanbietern ein. Um zu verstehen, welche Inhalte
        genutzt werden, und um Besuche von automatisierten Zugriffen zu
        unterscheiden, sendet jede Seite kurze Meldungen an den Server dieser
        Website:
      </p>
      <ul>
        <li>
          beim Laden der Seite: die aufgerufene Seite, ihren Titel und – wenn
          Sie über eine andere Website gekommen sind – deren Domain,
        </li>
        <li>
          bei der ersten Interaktion (Scrollen, Tippen oder Tastendruck): dass
          Sie mit der Seite interagiert haben,
        </li>
        <li>
          beim Verlassen der Seite oder beim Wechsel in einen anderen Tab: wie
          weit Sie die Seite gescrollt haben (in Prozent) und wie lange sie
          sichtbar geöffnet war.
        </li>
      </ul>
      <p>
        Dabei werden keine Kennungen vergeben und keine Daten auf Ihrem Endgerät
        gespeichert oder von dort ausgelesen. Ist in Ihrem Browser das Signal
        „Global Privacy Control“ aktiviert, sendet die Seite keine dieser
        Meldungen.
      </p>
      <p>
        Gespeichert werden der Zeitpunkt, die genannten Angaben, Browsertyp und
        Betriebssystem sowie das Land und der Netzbetreiber, die sich aus Ihrer
        IP-Adresse ergeben. Die IP-Adresse selbst wird nicht gespeichert.
        Stattdessen wird aus ihr ein Prüfwert gebildet, mit einem Schlüssel, der
        für jeden Tag neu erzeugt und nach zwei Tagen gelöscht wird. So lassen
        sich die Besuche eines Tages zählen; sobald der Schlüssel gelöscht ist,
        lässt sich der Prüfwert keiner IP-Adresse mehr zuordnen, und Besuche
        verschiedener Tage lassen sich nicht zu einem Nutzungsprofil
        zusammenführen.
      </p>
      <p>
        Die Einzeldaten werden nach 180 Tagen gelöscht. Danach bleiben nur
        Tageswerte ohne Personenbezug, etwa die Zahl der Besuche und
        Seitenaufrufe oder die durchschnittliche Lesezeit einer Seite. Eine
        Weitergabe an Dritte findet nicht statt.
      </p>
      <p>
        Rechtsgrundlage ist das berechtigte Interesse an einer bedarfsgerechten
        Gestaltung und einem sicheren Betrieb dieser Website (Art. 6 Abs. 1 lit.
        f DSGVO). Sie können dieser Verarbeitung jederzeit widersprechen (Art.
        21 DSGVO), indem Sie in Ihrem Browser „Global Privacy Control“
        aktivieren oder sich über die oben genannten Kontaktdaten melden.
      </p>
    </>
  );
}

function English() {
  return (
    <>
      <h2>Hosting</h2>
      <p>
        This website runs on servers of OVH GmbH, Oskar-Jäger-Straße 173, 50825
        Köln, in the Limburg data centre (Germany). The data that arises when
        you visit is processed there only; it is not transferred to countries
        outside the European Union. Legal basis is the legitimate interest in
        providing the website securely and efficiently (Art. 6(1)(f) GDPR).
      </p>

      <h2>Server log files</h2>
      <p>
        On every request to this website the server automatically records
        information your browser transmits:
      </p>
      <ul>
        <li>the page or file requested</li>
        <li>date and time of the request</li>
        <li>HTTP status code and amount of data transferred</li>
        <li>the website you came from (referrer)</li>
        <li>browser type and version, and operating system</li>
        <li>IP address</li>
      </ul>
      <p>
        This data serves the stable operation and the security of the website.
        Legal basis is Art. 6(1)(f) GDPR. The log files are deleted after seven
        days at the latest.
      </p>
      <p>
        From the log files a record of every request is stored without the IP
        address: the other details listed above, the country and network
        provider derived from the IP address, and the check value described
        under “Audience measurement without cookies”. These records are deleted
        after 180 days.
      </p>

      <h2>Audience measurement without cookies</h2>
      <p>
        This website sets no cookies and embeds no analytics or advertising
        services of third parties. To understand which content is used, and to
        tell visits from automated access, each page sends short messages to
        this website's own server:
      </p>
      <ul>
        <li>
          when the page has loaded: the page requested, its title and – if you
          came from another website – that website's domain,
        </li>
        <li>
          at the first interaction (scroll, tap or key press): that you
          interacted with the page,
        </li>
        <li>
          when you leave the page or switch to another tab: how far you scrolled
          the page (in percent) and how long it was visibly open.
        </li>
      </ul>
      <p>
        No identifier is assigned, and nothing is stored on or read from your
        device. If your browser sends the “Global Privacy Control” signal, the
        page sends none of these messages.
      </p>
      <p>
        Stored are the time, the information above, browser type and operating
        system, and the country and network provider derived from your IP
        address. The IP address itself is not stored. Instead, a check value is
        derived from it with a key that is generated anew for each day and
        deleted after two days. This allows the visits of one day to be counted;
        once the key is deleted, the check value can no longer be linked to an
        IP address, and visits on different days cannot be combined into a usage
        profile.
      </p>
      <p>
        The individual records are deleted after 180 days. After that only daily
        figures without personal data remain, such as the number of visits and
        page views or the average reading time of a page. Nothing is passed on
        to third parties.
      </p>
      <p>
        Legal basis is the legitimate interest in designing this website to meet
        its visitors' needs and in operating it securely (Art. 6(1)(f) GDPR).
        You can object to this processing at any time (Art. 21 GDPR) by enabling
        “Global Privacy Control” in your browser or by getting in touch through
        the contact details above.
      </p>
    </>
  );
}
