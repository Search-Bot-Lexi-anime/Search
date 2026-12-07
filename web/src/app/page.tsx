const features = [
  { title: "Discover anime", text: "Explore an organised anime index and find titles by name and alternate titles." },
  { title: "Made for mobile", text: "A responsive experience designed to feel natural on phones and inside Telegram." },
  { title: "Hindi anime focus", text: "A companion for discovering anime posts and Hindi-audio catalogue entries." },
];
export default function HomePage() {
  return <>
    <header className="shell topbar"><a className="brand" href="/" aria-label="Lexi Anime home">LEXI<span> ANIME</span></a><nav className="nav" aria-label="Main navigation"><a href="#features">Features</a><a href="https://t.me/lexianime" target="_blank" rel="noreferrer">Telegram</a></nav></header>
    <main>
      <section className="shell hero" aria-labelledby="hero-title"><span className="eyebrow">Your anime discovery companion</span><h1 id="hero-title">Find your next <span>anime</span> obsession.</h1><p>Discover anime titles, explore catalogue information and find your favourite stories with Lexi Anime.</p><div className="actions"><a className="button primary" href="/app">Open Anime Mini App</a><a className="button secondary" href="https://t.me/lexianime" target="_blank" rel="noreferrer">Telegram channel</a><a className="button secondary" href="#features">Discover features</a></div></section>
      <section className="shell features" id="features" aria-label="Lexi Anime features">{features.map((feature) => <article className="feature" key={feature.title}><h2>{feature.title}</h2><p>{feature.text}</p></article>)}</section>
    </main>
    <footer className="footer"><div className="shell">© {new Date().getFullYear()} Lexi Anime. Built for anime fans.</div></footer>
  </>;
}
