import styles from './LoginScreen.module.css';

// Coordinates are relative to the left artwork in frame 35:161; the top bar
// occupies the first 86 design pixels. Preserve each SVG's native geometry.
const decorations: ReadonlyArray<readonly [file: string, left: number, top: number, vertical?: boolean]> = [
  ...[254.4, 318, 498, 678].map(y => ['grid-h', 56, y - 1] as const),
  ['grid-v', 219, -42, true], ['grid-v', 381, -42, true], ['grid-v', 543, 74.4, true],
  ['orbit-xl', 354, 594.4], ['orbit-lg', 416, 664.4], ['orbit-md', 488, 736.4],
  ['orbit-sm', 546, 792.4], ['glow', 612, 858.4],
  ...[252.4, 316].flatMap(y => [215, 377, 539].map(x => ['node', x, y] as const)),
  ['node-dim', 215, 496], ['node-dim', 377, 496], ['node-focus', 612, 676], ['node-ring', 606, 670],
  ['tick-h', 112, 229], ['tick-v', 129, 214, true],
];

export function BrandRail() {
  return (
    <aside className={styles.rail} aria-label="平台介绍">
      <div className={styles.art} aria-hidden="true">
        {decorations.map(([file, left, y, vertical]) => (
          <img key={`${file}-${left}-${y}`} alt="" src={`/brand/${file}.svg`}
            className={vertical ? styles.vertical : undefined} style={{ left, top: y - 86 }} />
        ))}
        <i className={styles.diagonal} /><i className={styles.diagonalInner} />
      </div>
      <div className={styles.pitch}>
        <p className={styles.badge}>保研教育科研协作平台</p>
        <p className={styles.slogan}>让每一次交付都有据可查<span>让每一次成长都被看见</span></p>
        <p className={styles.tagline}>连接招生、教学与交付，协作有序。</p>
      </div>
      <p className={styles.signature}>协作有序，交付有据。</p>
    </aside>
  );
}
