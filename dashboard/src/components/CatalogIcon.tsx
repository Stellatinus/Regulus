// CatalogIcon is the square with the first letter of a catalog item, tinted
// with its colour (a plugin's kind, the amber of an app). The colour is data.
export function CatalogIcon({ name, color }: { name: string; color: string }) {
  return (
    <div className="catalog-icon" aria-hidden="true" style={{ background: `${color}1a`, borderColor: `${color}44`, color }}>
      {name.slice(0, 1).toUpperCase()}
    </div>
  );
}
