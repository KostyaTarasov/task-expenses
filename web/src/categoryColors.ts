const colors: Record<string, string> = {
  'продукты': '#1baf7a',
  'транспорт': '#2a78d6',
  'фастфуд и перекусы': '#eda100',
  'кафе и рестораны': '#eb6834',
  'здоровье и аптека': '#e34948',
  'личное': '#9b59b6',
  'развлечения': '#6250d6',
  'сигареты': '#8d6e63',
  'красота и уход': '#e87ba4',
  'связь и интернет': '#33a3e0',
  'подписки': '#2a2a6f',
  'подарки': '#d0457e',
  'одежда и обувь': '#772222',
  'прочее и непредвиденное': '#7a8a00',
  'жильё и ЖКХ': '#0e8a99',
  'покупки и хотелки': '#9c6b21',
  'налоги': '#6f2a53',
  'техника': '#3f6f2a',
  'путешествия': '#008300',
  'автомобиль': '#37474f',
  'бизнес: закупка': '#b927b9',
  'бизнес: реклама и услуги': '#2a5e92',
  'комиссии переводов': '#22775d',
  'кредиты': '#601b7e',
  'корректировка остатка': '#9c2183',
  'зарплата и премии': '#1b8a3a',
  'подработка': '#b94427',
  'доход от бизнеса': '#2762b9',
  'продажа вещей': '#9c8321',
  'подарки и помощь': '#2727b9',
  'кэшбэк и возвраты': '#6f2a38',
  'доход от инвестиций': '#2a536f',
  'проценты по вкладам': '#219c83',
  'прочее': '#774c22',
}

export const otherColor = '#8a958f'

export const categoryColor = (category: string) => colors[category] ?? otherColor

export const categoryColors = colors

export function categoryShade(category: string, index: number) {
  const base = categoryColor(category)
  const share = Math.min(index * 0.12, 0.72)
  return '#' + [1, 3, 5].map(at => {
    const value = parseInt(base.slice(at, at + 2), 16)
    return Math.round(value + (255 - value) * share).toString(16).padStart(2, '0')
  }).join('')
}
