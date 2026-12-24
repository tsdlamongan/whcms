# Design

WHCMS has two areas with their own look. The **admin area** is where staff work
all day, so it is dense: small type, tables, few pictures. The **client area**
(portal, store and account) is where customers buy and pay, so it has more space
and one clear action per screen.

People who come from another hosting panel should find their way without a
manual. We therefore keep the terms and the places they expect: Clients, Orders,
Billing and Support in the top menu, filters above a table, a cart in the
header. Familiar is where it ends. Do not copy markup, stylesheets, images, icons
or texts from another product into this repository.

The values below come from the stylesheets. When they differ, the stylesheet is
right and this page needs a fix.

## Both areas

- **Type:** Open Sans, 14px body. Icons are Font Awesome 6, always next to a
  label or with an `aria-label`.
- **Money and dates:** use `MoneyText`, `CaPrice` and `DateText`, never your own
  format. Amounts are whole rupiah, dates are in Asia/Jakarta.
- **Status is text plus colour.** The word carries the meaning, the colour only
  helps to scan.
- **Every list has four states:** loading, empty (say why, and what to do next),
  error (say what failed), and filled. Every paginated list has a page size
  selector.
- **Every button answers.** It disables itself and shows a spinner while the
  request runs, then the page shows the result.
- **Destructive actions** are red, sit apart from the main action and ask for
  confirmation.
- **Keyboard and contrast:** everything works with the keyboard and shows a focus
  ring. New text needs a contrast of 4.5:1.
- **Scope:** admin rules start with `.hp-admin`, client rules with `.ca`. Neither
  may reach the other area.

## Admin area (HostPanel)

Stylesheet: [`hostpanel.css`](../frontend/src/lib/styles/hostpanel.css).
Components: [`components/hp`](../frontend/src/lib/components/hp). Labels are in
English.

| Use | Colour |
|---|---|
| Top bar, table header, footer | `#1A4D80` |
| Main button, link, help text | `#337AB7` |
| Sidebar link | `#202F60` |
| Page, panel | `#F6F6F6`, `#FFFFFF` |
| Body text | `#333333` |

| Badge | Colour |
|---|---|
| active | `#46A546` |
| pending | `#F89406` |
| suspended | `#0768B8` |
| terminated | `#C43C35` |
| cancelled, inactive | `#BFBFBF` |
| fraud | `#000000` |

**Frame.** A navy top bar with the menus, a sidebar that depends on the section
([`nav.ts`](../frontend/src/lib/components/hp/nav.ts)), the content, and a navy
footer. The sidebar can be minimised. On a phone the menus move into a drawer.

**List page.** Title, filter panel, record count with the page size, table
(`hp-table`), pager. The first column identifies the row and links to it. Bulk
actions appear above the table when rows can be selected.

**Form page.** One `hp-formrow` per field: label on the left, control, help text
below. Long settings are split into `hp-tabs`. Save sits at the end of the form.

**Detail page.** Title with the record's status, then `HpPanel` blocks. The
panel people need most comes first.

**Dashboard.** Four stat cards for work that is waiting, then panels that each
admin can collapse. A number links to the list behind it.

## Client area

Stylesheet: [`client.css`](../frontend/src/lib/styles/client.css). Components:
[`components/ca`](../frontend/src/lib/components/ca). Texts go through `t()` in
Indonesian and English.

This look is the `default` theme. Colours, font, radius and width are tokens at
the top of the stylesheet, and [THEMES.md](THEMES.md) explains how a theme
changes them. Use the tokens and never a literal colour.

**Frame.** Header with the company logo, knowledgebase search and cart. Below it
the menu (Store on the left, Account on the right), a breadcrumb, the content
(1140px at most) and the footer with the language switch.

**Portal home.** Domain search first, because most orders start there. Then the
product groups, help links and account links.

**Store.** Categories in a sidebar, product cards with the feature list on the
left and price and order button on the right. Green buttons move an order
forward; blue is every other main action.

**Cart and checkout.** The order summary sits next to the items and shows the
total due today, tax included.

**Invoice.** Number and status first, then the items with the total. The payment
panel stands apart, so that paying never needs a search.

**Small screens.** Layouts start at phone width and grow at 576, 768, 992 and
1200px. Make a new control about 44px high when people tap it on a phone.
