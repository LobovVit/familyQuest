import type { BenefitType, ChoreDraft } from '../../domain/models'
import type { ActivityFilters } from './library'
import { benefitLabels } from '../shared/labels'

export type ChoreIdea = {
  title: string
  description: string
  age: number
  minutes: number
  benefitType: BenefitType
}

export const choreIdeas: ChoreIdea[] = [
  { title: 'Вернуть игрушки на места', description: 'Выбери три игрушки и положи их в корзину. Если не знаешь куда, спроси взрослого.', age: 3, minutes: 5, benefitType: 'home' },
  { title: 'Найти пары носков', description: 'Разложи чистые носки парами по цвету и рисунку. Носки без пары отложи вместе.', age: 3, minutes: 5, benefitType: 'family' },
  { title: 'Приготовить одежду на завтра', description: 'Вместе со взрослым выбери, что наденешь утром, и сложи в одном месте.', age: 4, minutes: 5, benefitType: 'self' },
  { title: 'Разложить салфетки к ужину', description: 'Посчитай, сколько человек будет за столом. Положи каждому по салфетке.', age: 4, minutes: 5, benefitType: 'family' },
  { title: 'Сделать открытку для близкого', description: 'Вспомни, кто тебя сегодня порадовал. Нарисуй ему маленькое спасибо.', age: 4, minutes: 10, benefitType: 'care' },
  { title: 'Собрать рюкзак', description: 'Сверься с расписанием на завтра. Положи нужные тетради, книги и пенал, а лишнее оставь дома.', age: 6, minutes: 10, benefitType: 'self' },
  { title: 'Полить цветы вместе', description: 'Узнай у взрослого, какому растению нужна вода и сколько. Полей его и вытри капли.', age: 6, minutes: 5, benefitType: 'care' },
  { title: 'Навести порядок на полке', description: 'Выбери одну полку на уровне рук. Расставь любимые книги так, чтобы было легко их найти.', age: 6, minutes: 10, benefitType: 'home' },
  { title: 'Подготовить настольную игру', description: 'Спроси, во что хочется сыграть. Освободи место, разложи поле и проверь, всем ли хватит фишек.', age: 7, minutes: 10, benefitType: 'family' },
  { title: 'Сложить чистые полотенца', description: 'Сложи полотенца, раздели большие и маленькие и убери на их полку.', age: 7, minutes: 10, benefitType: 'home' },
  { title: 'Разобрать письменный стол', description: 'Сложи записи по предметам, проверь ручки и оставь место для раскрытой тетради.', age: 8, minutes: 15, benefitType: 'self' },
  { title: 'Составить список покупок', description: 'Уточни, чего не хватает дома. Запиши названия и количество, затем сверь список со взрослыми.', age: 9, minutes: 10, benefitType: 'family' },
  { title: 'Помочь близкому с делом', description: 'Спроси, с чем нужна помощь, договоритесь об одном небольшом деле и сделайте его вместе.', age: 9, minutes: 15, benefitType: 'care' },
  { title: 'Проверить запасы для творчества', description: 'Проверь, сколько осталось бумаги и карандашей. Отдельно запиши, что пора пополнить.', age: 10, minutes: 10, benefitType: 'home' },
  { title: 'Продумать семейный завтрак', description: 'Уточни пожелания, посмотри, что есть дома, и предложи два варианта завтрака на выбор.', age: 11, minutes: 15, benefitType: 'family' },
  { title: 'Спланировать неделю', description: 'Отметь важные события и занятия. Оставь время на отдых и обсуди, где понадобится помощь.', age: 12, minutes: 15, benefitType: 'self' },
  { title: 'Подготовить семейный вечер', description: 'Собери пожелания, предложи время и занятие. Договорись с близкими, кто что подготовит.', age: 13, minutes: 20, benefitType: 'family' },
  { title: 'Сравнить два плана выходного дня', description: 'Для каждого варианта прикинь время, дорогу и расходы. Обсуди с семьёй, что удобнее для всех.', age: 15, minutes: 20, benefitType: 'family' },
]

export function matchesChore(idea: ChoreIdea, filters: ActivityFilters, benefit: string) {
  const searchable = [idea.title, idea.description, benefitLabels[idea.benefitType]].join(' ')
  return (!filters.age || idea.age <= filters.age) && idea.minutes <= filters.minutes &&
    (!benefit || idea.benefitType === benefit) &&
    searchable.toLocaleLowerCase('ru').includes(filters.query.trim().toLocaleLowerCase('ru'))
}

export function oneOffChore(
  idea: Pick<ChoreIdea, 'title' | 'description' | 'benefitType'>,
  date: string,
  participantIds: number[],
): ChoreDraft {
  return {
    title: idea.title, description: idea.description, benefitType: idea.benefitType,
    schedule: 'once', onceDate: date, timeWindow: '', baseValue: 20, executionMode: 'assigned', participantIds,
  }
}
